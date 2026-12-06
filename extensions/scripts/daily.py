"""Run a locked native main with pipe-only credentials and a result-only stdout."""
from contextlib import redirect_stderr, redirect_stdout
import json
import os
from pathlib import Path
import re
import runpy
import sys

HERE = Path(__file__).resolve().parent
NATIVE = HERE.parent / "third_party" / "workbuddy_daily"
DETAILS = {"success": "daily_complete", "failed": "daily_failed",
           "skipped": "daily_skipped", "unknown": "result_unconfirmed"}


def number(value):
    if isinstance(value, str) and value.isascii() and value.isdigit() and len(value) <= 16:
        value = int(value)
    if type(value) in (int, float) and 0 <= value <= 2**53 - 1 and int(value) == value:
        return int(value)
    return None


def delayed_credit(row):
    return (row.get("credit_delayed") or row.get("creditDelayed")
            or any("待入账" in str(row.get(k)) for k in ("msg", "message")))


class Credits(dict):
    """Only called from native confirmation branches, once per receipt key."""
    def record(self, key, http, payload, value):
        credit = number(value)
        if (credit is None or not 200 <= http < 300
                or str(payload.get("code")) not in ("0", "200")):
            return
        pending = [payload]
        while pending:
            row = pending.pop()
            if delayed_credit(row) or row.get("already_claimed") or row.get("alreadyClaimed"):
                return
            message = " ".join(str(row.get(k) or "") for k in ("msg", "message")).lower()
            if any(marker in message for marker in ("already", "已签", "已领", "已兑换")):
                return
            pending.extend(row[k] for k in ("data", "result", "resp", "response")
                           if isinstance(row.get(k), dict))
        self.setdefault(key, credit)


class TaskRows:
    """Passive account snapshot. Only explicit receipt keys can populate reward."""
    MAX_ROWS = 512
    LABELS = {"sign": "每日签到", "travel": "猫猫旅行", "redeem": "连登兑换",
              "gift": "礼包", "compensation": "补偿"}

    def __init__(self, labels, secret, snapshot=False):
        self.snapshot = snapshot
        self.labels = labels
        self.secret = secret
        self.rows = {}
        self.steps = []
        self.partial = False

    def item(self, key, title=None):
        if (not re.fullmatch(r"[a-zA-Z0-9_.:-]{1,160}", key)
                or (self.secret and self.secret in key)
                or (key not in self.rows and len(self.rows) >= self.MAX_ROWS)):
            self.partial = True
            return None
        row = self.rows.setdefault(key, dict(id=key, name="", status="unknown",
                                             current=None, target=None, reward=None))
        if self.safe_title(title):
            row["name"] = title.strip()
        return row

    def safe_title(self, title):
        return (isinstance(title, str) and title.strip() and title.isprintable()
                and len(title.encode("utf-8")) <= 240
                and not (self.secret and self.secret in title)
                and not re.search(r"https?://|bearer |[A-Za-z0-9_-]{40,}", title, re.I))

    def step(self, name, status):
        if len(self.steps) >= 128 or not self.safe_title(name):
            self.partial = True
            return
        self.steps.append(dict(name=name.strip(), status=status))

    @staticmethod
    def update(row, status, current, target, reward):
        # Partial or lagging readbacks must not erase confirmed fields.
        if row["status"] == "claimed" and status not in ("claimed", "unknown"):
            return
        if status != "unknown":
            row["status"] = status
        for key, value in (("current", current), ("target", target), ("reward", reward)):
            value = number(value)
            if value is not None:
                row[key] = value

    def growth(self, rows):
        for raw in rows:
            if not isinstance(raw, dict):
                continue
            code = raw.get("task_code") or raw.get("code")
            if not isinstance(code, str) or not code.strip():
                continue
            code = code.strip()
            title = (raw.get("title") or raw.get("task_title") or raw.get("task_name")
                     or raw.get("name") or self.labels.get(code))
            row = self.item("growth:" + code, title)
            if row is None:
                continue
            status = str(raw.get("accept_status") or raw.get("status") or "").strip().lower()
            if str(raw.get("claimed")).lower() == "true" or status == "claimed":
                status = "claimed"
            elif raw.get("locked") is True:
                status = "locked"
            elif status in ("already_accepted", "in_progress"):
                status = "accepted"
            elif status not in ("completed", "accepted", "available", "not_accepted", "locked", "pending"):
                status = "unknown"
            progress = raw.get("progress")
            if not isinstance(progress, dict):
                progress = {}
            self.update(row, status, progress.get("current"), progress.get("target"),
                        observed_credit(raw) if self.snapshot and status == "claimed" else None)

    def campaign(self, camp, task, progress, specs):
        code = task.get("task_code")
        if not isinstance(code, str) or not code:
            return
        spec = next((s for s in specs if s["code"] == camp), {})
        fallback = task.get("title") or task.get("task_name")
        if not self.safe_title(fallback):
            fallback = "邀请" if code == "invite" else "名称未确认（%s）" % code
        label = next((t["label"] for t in spec.get("tasks", []) if t["task"] == code), fallback)
        row = self.item(f"campaign:{camp}:{code}", spec.get("label", camp) + " · " + label)
        if row is not None:
            status = ("claimed" if progress.get("claimed_at") else
                      "completed" if progress.get("completed_at") else "unknown")
            self.update(row, status, progress.get("progress"), task.get("target_count"),
                        observed_credit(progress) if self.snapshot and status == "claimed" else None)

    def finish(self, receipts, signed):
        if signed:
            row = self.item("sign", self.LABELS["sign"])
            if row is not None:
                row["status"] = "completed"
        for key, value in receipts.items():
            if isinstance(key, tuple):
                key = ":".join(key) if key[0] in ("growth", "campaign") else key[0]
            row = self.item(key)
            if row is not None:
                if not row["name"]:
                    self.item(key, self.LABELS.get(key) or self.labels.get(key.split(":")[-1]))
                row["status"] = "claimed"
                row["reward"] = (row["reward"] or 0) + value
        for row in self.rows.values():
            row["reward"] = number(row["reward"])
        return sorted(self.rows.values(), key=lambda row: row["id"] != "sign")


def expired(status, payload):
    """Used only after the native channel and account restriction checks."""
    if status != 401 or not isinstance(payload, dict) or str(payload.get("code")) == "11140":
        return False
    message = str(payload.get("msg") or payload.get("message") or "").lower()
    return str(payload.get("code")) == "401" or any(
        marker in message for marker in ("token expired", "invalid token", "token has expired", "令牌已过期"))


def observed_credit(raw, field="credit_granted"):
    # A listed reward or a claim flag does not prove the credited amount.
    if delayed_credit(raw):
        return None
    return number(raw.get(field))


def inspect_accounts(native, realm, accounts, emit):
    """Call only the pinned readers. Never enter either native main."""
    from daily_http import Session

    cn = realm == "cn"
    labels = native["TASK_NAME_CN" if cn else "GROWTH_TASK_LABELS"]
    receipts = native["_credits"]
    Session.inspect_only = True
    try:
        for account in accounts:
            uid = account["uid"]
            token = account["access_token" if cn else "token"]
            receipts.clear()
            rows = receipts.tasks = TaskRows(labels, token, snapshot=True)
            done = total = s = None
            Session.read_failed = False
            try:
                if cn:
                    s = native["new_api"](token)
                    s.headers["X-User-Id"] = uid
                    data = native["_checkin_status"](s)
                else:
                    res = native["post_json"](native["STATUS_PATH"], token, uid, retries=1)
                    data = native["json_of"](res).get("data") or {}
                checked = data.get("today_checked_in", data.get("todayCheckedIn"))
                if checked in (True, 1) or data.get("active") is True:
                    row = rows.item("sign", "每日签到")
                    row["streak_days"] = number(data.get("streak_days", data.get("streakDays")))
                    if checked in (True, 1):
                        row["status"] = "completed"
                        field = "today_credit" if "today_credit" in data else "todayCredit"
                        row["reward"] = observed_credit(data, field)
                    elif checked in (False, 0):
                        row["status"] = "pending"
                elif data.get("active") is not False:
                    rows.partial = True
            except Exception:
                rows.partial = True
            try:
                if cn:
                    snap = native["_build_task_snapshot"](s)
                    rows.partial |= bool(snap.get("errors"))
                    desktop = snap["sources"]["desktop"]
                    if desktop["ok"]:
                        done = native["_summarize_task_completion"](desktop["rows"], {})[0]
                        total = len(desktop["rows"])
                    for spec in native["CAMPAIGN_SPECS"]:
                        native["campaign_tasks"](s, uid, spec["code"])
                else:
                    native["fetch_growth_tasks"](token, uid)
            except Exception:
                rows.partial = True
            rows.partial |= Session.read_failed
            emit(uid, "unknown", receipts, done, total)
    finally:
        Session.inspect_only = False


def main():
    realm, = sys.argv[1:]
    inspect = realm.startswith("inspect-")
    if inspect:
        realm = realm.removeprefix("inspect-")
    script = {"cn": "workbuddy_daily.py", "global": "workbuddy_intl_daily.py"}[realm]
    state = os.environ["WORKBUDDY_STATE_DIR"].strip()
    if not state:
        raise ValueError()
    if inspect:
        # Native module import initializes STATE_DIR. Avoid creating per-account state.
        os.environ["WORKBUDDY_STATE_DIR"] = str(HERE)
    else:
        Path(state).mkdir(parents=True, exist_ok=True)
    for key in list(os.environ):
        if key.startswith("WORKBUDDY_") and key != "WORKBUDDY_STATE_DIR":
            del os.environ[key]
    sys.path[:0] = [str(HERE), str(NATIVE / "deps")]
    sys.argv = [script] + (["--no-desktop"] if realm == "cn" else [])
    accounts = []
    pending = set()
    for item in json.load(sys.stdin):
        uid, token = item["uid"], item["token"]
        if (not isinstance(uid, str) or not uid or uid in pending
                or not isinstance(token, str) or not token):
            raise ValueError()
        pending.add(uid)
        accounts.append({"uid": uid, "note": "", "access_token" if realm == "cn" else "token": token})

    output = sys.stdout

    def emit(uid, status, receipts, done=None, total=None, before=None, after=None, token_expired=False):
        pending.remove(uid)
        detail = "token_expired" if token_expired and status == "failed" else DETAILS[status]
        row = dict(uid=uid, status=status, detail=detail,
                   reward=number(sum(receipts.values())) if receipts else None,
                   done=number(done), total=number(total), before=number(before), after=number(after))
        items = receipts.tasks.finish(receipts, status == "success")
        if items:
            row["tasks"] = items
        if receipts.tasks.steps:
            row["steps"] = receipts.tasks.steps
        if receipts.tasks.partial:
            row["tasks_partial"] = True
        print(json.dumps(row), file=output, flush=True)

    with open(os.devnull, "w", encoding="utf-8") as sink, redirect_stdout(sink), redirect_stderr(sink):
        native = runpy.run_path(str(NATIVE / script))
        if inspect:
            inspect_accounts(native, realm, accounts, emit)
        else:
            native["main"](accounts, emit)
    if pending:
        raise RuntimeError()


if __name__ == "__main__":
    try:
        main()
    except Exception:
        # Arguments, request failures and upstream exceptions may contain secrets.
        sys.exit(1)
