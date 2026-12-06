"""Run a locked native main with pipe-only credentials and a result-only stdout."""
from contextlib import redirect_stderr, redirect_stdout
import json
import os
from pathlib import Path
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
            if any(row.get(k) for k in ("already_claimed", "alreadyClaimed", "credit_delayed", "creditDelayed")):
                return
            message = str(row.get("msg") or row.get("message") or "").lower()
            if any(marker in message for marker in ("already", "已签", "已领", "已兑换", "待入账")):
                return
            pending.extend(row[k] for k in ("data", "result", "resp", "response")
                           if isinstance(row.get(k), dict))
        self.setdefault(key, credit)


def expired(status, payload):
    """Used only after the native channel and account restriction checks."""
    if status != 401 or not isinstance(payload, dict) or str(payload.get("code")) == "11140":
        return False
    message = str(payload.get("msg") or payload.get("message") or "").lower()
    return str(payload.get("code")) == "401" or any(
        marker in message for marker in ("token expired", "invalid token", "token has expired", "令牌已过期"))


def main():
    realm, = sys.argv[1:]
    script = {"cn": "workbuddy_daily.py", "global": "workbuddy_intl_daily.py"}[realm]
    state = os.environ["WORKBUDDY_STATE_DIR"].strip()
    if not state:
        raise ValueError()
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
        print(json.dumps(row), file=output, flush=True)

    with open(os.devnull, "w", encoding="utf-8") as sink, redirect_stdout(sink), redirect_stderr(sink):
        native = runpy.run_path(str(NATIVE / script))
        native["main"](accounts, emit)
    if pending:
        raise RuntimeError()


if __name__ == "__main__":
    try:
        main()
    except Exception:
        # Arguments, request failures and upstream exceptions may contain secrets.
        sys.exit(1)
