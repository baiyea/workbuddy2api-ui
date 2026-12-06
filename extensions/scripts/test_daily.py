import io
import json
import os
from pathlib import Path
import runpy
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from unittest.mock import patch
from urllib.parse import urlsplit

HERE = Path(__file__).resolve().parent
NATIVE = HERE.parent / "third_party" / "workbuddy_daily"
sys.path.insert(0, str(NATIVE / "deps"))

import requests


def response(data, code=0, status=200):
    resp = requests.Response()
    resp.status_code = status
    resp._content = json.dumps({"code": code, "data": data}).encode()
    return resp


def gateway(session, request, **kwargs):
    path = urlsplit(request.url).path
    if request.headers.get("Authorization") == "Bearer invalid":
        return response({}, 401, 401)
    if path.endswith("/checkin-activity-status"):
        return response({"active": True})
    if path.endswith("/daily-checkin"):
        return response({"credit": 12})
    if path.endswith("/heatmap"):
        return response({"today": "2026-12-06", "cells": [{"date": "2026-12-06", "score": 1}]})
    if path.endswith("/growth/tasks"):
        return response({"tasks": [{"task_code": "first_chat", "accept_status": "claimed"}]})
    if path.endswith("/get-user-resource-summary"):
        return response({"Packages": [{"CycleRemainCapacity": 0}]})
    if path.endswith("/console/as/conversations/"):
        return response({"id": "private-conversation"})
    if path.endswith("/buddy/visible"):
        return response({"has_buddy": True})
    return response({})


class DailyTest(unittest.TestCase):
    def run_daily(self, realm, handler=gateway, accounts=None):
        out, err = io.StringIO(), io.StringIO()
        calls = []
        def send(session, req, **kw):
            calls.append((req, kw.get("verify"), session.trust_env))
            return handler(session, req, **kw)

        accounts = accounts or [{"uid": "u", "token": "private-token"}]
        with tempfile.TemporaryDirectory() as folder:
            env = {"WORKBUDDY_STATE_DIR": folder, "WORKBUDDY_TOKEN": "foreign",
                   "WORKBUDDY_SKIP_TASKS": "checkin", "PUSHPLUS_TOKEN": "foreign"}
            with patch.dict(os.environ, env), patch.object(sys, "path", list(sys.path)), \
                    patch.object(sys, "argv", ["daily.py", realm]), \
                    patch.object(sys, "stdin", io.StringIO(json.dumps(accounts))), \
                    patch.object(requests.Session, "send", send), patch("time.sleep"), \
                    patch("socket.socket.connect", side_effect=RuntimeError) as connect, \
                    patch("os.path.expanduser", side_effect=RuntimeError) as home, \
                    redirect_stdout(out), redirect_stderr(err):
                try:
                    runpy.run_path(str(HERE / "daily.py"), run_name="__main__")
                except SystemExit as exc:
                    self.assertIn(exc.code, (None, 0))
                connect.assert_not_called()
                home.assert_not_called()
            for path in Path(folder).rglob("*"):
                self.assertNotIn("token", path.name.lower())
                if path.is_file():
                    self.assertNotIn(b"private-token", path.read_bytes())
        self.assertEqual(err.getvalue(), "")
        self.assertNotIn("private", out.getvalue())
        for req, verify, trust_env in calls:
            self.assertIs(verify, True)
            self.assertFalse(trust_env)
            self.assertTrue(req.url.startswith("https://"))
            self.assertNotIn("pushplus", req.url)
            self.assertNotIn("refresh", req.url)
        return [json.loads(s) for s in out.getvalue().splitlines()], [r for r, _, _ in calls]

    def test_inspect_reads_only_actual_rows_and_granted_credit(self):
        def handler(session, req, **kw):
            if req.headers.get("Authorization") == "Bearer invalid":
                return response({},401,401)
            if req.url.endswith("/checkin-activity-status"):
                return response({"today_checked_in":True,"today_credit":100,"streak_days":68})
            if req.url.endswith("/growth/tasks"):
                return response({"tasks":[{"code":"first_chat","status":"claimed","reward_credit":999},
                    {"code":"extra","status":"claimed","credit_granted":0},
                    {"code":"later","status":"claimed","credit_granted":4,"credit_delayed":True}]})
            return response({"tasks":[{"task_code":"invite","target_count":1,"reward_credit":100}]})
        for realm in ("cn","global"):
            results,calls=self.run_daily("inspect-"+realm,handler,[
                {"uid":"bad","token":"invalid"}, {"uid":"ok","token":"private-token"}])
            self.assertFalse(results[0].get("tasks"))
            self.assertTrue(results[0]["tasks_partial"])
            self.assertFalse(results[1].get("steps"))
            rows={t["id"]:t for t in results[1]["tasks"]}
            self.assertEqual(rows["sign"]["reward"],100)
            self.assertEqual(rows["sign"]["streak_days"],68)
            self.assertIsNone(rows["growth:first_chat"]["reward"])
            self.assertEqual(rows["growth:extra"]["reward"],0)
            self.assertIsNone(rows["growth:later"]["reward"])
            self.assertEqual(len(rows),6 if realm=="cn" else 4)
            for req in calls:
                self.assertTrue(req.method=="GET" and urlsplit(req.url).path.endswith("/tasks")
                                or req.method=="POST" and req.url.endswith("/checkin-activity-status"))
        from daily_http import Session
        with patch.object(Session,"inspect_only",True), patch.object(requests.Session,"send") as send:
            for path in ("/v2/billing/meter/daily-checkin", "/activity/growth/tasks/first_chat/claim",
                         "/activity/growth/tasks/first_chat/accept"):
                with self.assertRaises(ValueError):
                    Session().post("https://www.workbuddy.cn" + path, json={})
            send.assert_not_called()

    def test_partial_readback_preserves_confirmed_fields(self):
        from daily import TaskRows
        rows = TaskRows({}, "secret", snapshot=True)
        rows.growth([dict(code="x", status="accepted", progress=dict(current=1, target=3)),
                     dict(code="x", progress=dict(current=0))])
        rows.campaign("event", dict(task_code="x", target_count=3),
                      dict(claimed_at="today", credit_granted=0, progress=3), [])
        rows.campaign("event", dict(task_code="x"), dict(claimed_at="today"), [])
        x, y = rows.finish({}, False)
        self.assertEqual((x["status"], x["current"], x["target"]), ("accepted", 0, 3))
        self.assertEqual((y["reward"], y["current"], y["target"]), (0, 3, 3))

    def test_pending_message_never_proves_credit(self):
        from daily import Credits, observed_credit
        data = dict(credit_granted=20, msg="成功", message="积分待入账")
        self.assertIsNone(observed_credit(data))
        receipts = Credits()
        receipts.record("sign", 200, dict(code=0, data=data), 20)
        self.assertFalse(receipts)

        def delayed(session, req, **kw):
            if req.url.endswith("/checkin-activity-status"):
                r = response(dict(today_checked_in=True, today_credit=20))
                r._content = json.dumps(dict(r.json(), msg="积分待入账")).encode()
                return r
            return gateway(session, req, **kw)
        for realm in ("cn", "global"):
            results, _ = self.run_daily("inspect-" + realm, delayed)
            self.assertTrue(all(t["reward"] is None for t in results[0]["tasks"]))

    def test_malformed_status_does_not_prove_sign_in(self):
        def malformed(session, req, **kw):
            if req.url.endswith("/checkin-activity-status"):
                return response(dict(active=True, today_checked_in="false"))
            if req.url.endswith("/daily-checkin"):
                return response({}, 403, 403)
            return gateway(session, req, **kw)
        for realm in ("cn", "global"):
            results, _ = self.run_daily(realm, malformed)
            self.assertNotEqual(results[0]["status"], "success", realm)
            self.assertIsNone(results[0]["reward"])

    def test_cn_failed_readback_cannot_prove_sign_in(self):
        submitted = False
        def handler(session, req, **kw):
            nonlocal submitted
            if req.url.endswith("/daily-checkin"):
                submitted = True
                return response({}, 10001)
            if submitted and req.url.endswith("/checkin-activity-status"):
                return response(dict(today_checked_in=True), 403, 403)
            return gateway(session, req, **kw)
        results, _ = self.run_daily("cn", handler)
        self.assertTrue(submitted)
        self.assertNotEqual(results[0]["status"], "success")

    def test_campaign_and_distinct_travel_receipts(self):
        from daily import Credits, TaskRows
        rows = TaskRows({}, "secret")
        for camp in ("one", "two"):
            rows.campaign(camp, {"task_code":"chat","reward_credit":50,"target_count":3},
                          {"claimed_at":"today"} if camp=="one" else {}, [])
        receipts = Credits()
        for ref in ("1", "1", "2"):
            receipts.record(("travel", ref), 200, {"code":0}, 5)
        receipts.record(("campaign","one","chat"), 200, {"code":0}, 0)
        result = {t["id"]: t for t in rows.finish(receipts, False)}
        self.assertEqual(result["travel"]["reward"], 10)
        self.assertEqual(result["campaign:one:chat"]["reward"], 0)
        self.assertIsNone(result["campaign:two:chat"]["reward"])
        self.assertIsNone(result["campaign:one:chat"]["current"])
        self.assertEqual(result["campaign:two:chat"]["status"], "unknown")

    def test_observed_tasks_only_and_per_account_isolation(self):
        def handler(session, req, **kw):
            if req.url.endswith("/growth/tasks"):
                if req.headers.get("Authorization") == "Bearer other":
                    return response({"tasks":[]})
                return response({"tasks":[
                    {"task_code":"new_code","title":"平台任务","accept_status":"accepted",
                     "progress":{"current":0,"target":3},"reward_credit":999},
                    {"task_code":"first_chat","claimed":True,"reward_credit":100},
                    {"task_code":"mystery","name":"private-token","progress":{"target":2}}
                ]})
            return gateway(session, req, **kw)
        for realm in ("cn", "global"):
            results, _ = self.run_daily(realm, handler, accounts=[
                {"uid":"u","token":"private-token"},{"uid":"v","token":"other"}])
            items = {t["id"]: t for t in results[0]["tasks"]}
            self.assertEqual(len(items), len(results[0]["tasks"]))
            self.assertEqual(items["growth:new_code"], dict(id="growth:new_code", name="平台任务",
                             status="accepted", current=0, target=3, reward=None))
            self.assertEqual(items["growth:first_chat"]["status"], "claimed")
            self.assertIsNone(items["growth:first_chat"]["reward"])
            self.assertEqual(items["growth:mystery"]["status"], "unknown")
            self.assertIsNone(items["growth:mystery"]["current"])
            self.assertEqual([t["id"] for t in results[1]["tasks"]], ["sign"])

    def test_cn_isolated_failed_account_then_checkin(self):
        results, calls = self.run_daily("cn", accounts=[
            {"uid": "bad", "token": "invalid"}, {"uid": "u", "token": "private-token"}])
        self.assertEqual(results[0], dict(uid="bad", status="failed", detail="token_expired",
                                         reward=None, done=None, total=None, before=None, after=None))
        steps = results[1].pop("steps")
        self.assertIn({"name":"每日签到","status":"called"}, steps)
        self.assertNotIn("steps", results[0])
        self.assertEqual(results[1].pop("tasks")[0]["reward"], 12)
        self.assertEqual(results[1], dict(uid="u", status="success", detail="daily_complete",
                                         reward=12, done=1, total=1, before=0, after=0))
        self.assertEqual(calls[0].headers["X-User-Id"], "bad")
        self.assertEqual(calls[1].headers["X-User-Id"], "u")

    def test_global_full_native_flow(self):
        results, calls = self.run_daily("global")
        steps = results[0].pop("steps")
        self.assertIn({"name":"每日签到","status":"called"}, steps)
        self.assertIn({"name":"完成一次对话","status":"skipped"}, steps)
        self.assertEqual(results[0].pop("tasks")[0]["reward"], 12)
        self.assertEqual(results, [dict(uid="u", status="success", detail="daily_complete",
                                        reward=12, done=1, total=1, before=0, after=0)])
        paths = [urlsplit(r.url).path for r in calls]
        for path in ("/v2/report", "/v2/chat/completions", "/console/as/conversations/",
                     "/activity/growth/tasks"):
            self.assertIn(path, paths)

    def test_balances_and_delayed_credit_are_not_rewards(self):
        for realm in ("cn", "global"):
            with self.subTest(realm=realm):
                balances = iter([{}, {"Packages": [{"CycleRemainCapacity": 57}]}])
                def delayed(session, req, **kw):
                    if req.url.endswith("/daily-checkin"):
                        return response({"credit": 22, "credit_delayed": True})
                    if req.url.endswith("/get-user-resource-summary"):
                        return response(next(balances))
                    return gateway(session, req, **kw)
                results, _ = self.run_daily(realm, delayed)
                self.assertIsNone(results[0]["before"])
                self.assertEqual(results[0]["after"], 57)
                self.assertIsNone(results[0]["reward"])

    def test_explicit_zero_and_missing_confirmation(self):
        for realm in ("cn", "global"):
            for active in (True, False):
                with self.subTest(realm=realm, active=active):
                    def reply(session, req, **kw):
                        if req.url.endswith("/checkin-activity-status"):
                            return response({"active": active})
                        if req.url.endswith("/daily-checkin"):
                            return response({"credit": 0})
                        return gateway(session, req, **kw)
                    results, _ = self.run_daily(realm, reply)
                    self.assertEqual(results[0]["reward"], 0 if active else None)
                    self.assertEqual(results[0]["status"], "success" if active else "unknown")

    def test_no_cross_session_cleanup_or_desktop_control(self):
        with tempfile.TemporaryDirectory() as folder, patch.dict(os.environ, {"WORKBUDDY_STATE_DIR": folder}), \
                patch.object(sys, "argv", ["daily.py", "--no-desktop"]):
            native = runpy.run_path(str(NATIVE / "workbuddy_daily.py"))
            s = native["new_api"]("fake")
            with patch.object(requests.Session, "send", return_value=response({}, 10105)) as send:
                self.assertEqual(native["_web_conversation_create"](s, "test"), "")
                self.assertFalse(native["_web_conversation_release"](s, "foreign", delete=True))
                self.assertEqual(send.call_count, 1)
                with self.assertRaises(ValueError):
                    s.get("http://www.workbuddy.cn/", verify=False)
                self.assertEqual(send.call_count, 1)
            fn = native["t_workstation"]
            with patch.object(sys, "platform", "win32"), patch.dict(fn.__globals__, {
                "prog": lambda *_: ("pending", 0, 1),
                "swap_info": lambda *_: self.fail("local desktop access"),
            }):
                fn(s, "u", "", lambda _: None, "fake")


    def test_transport_limits_destinations_and_redirects(self):
        with tempfile.TemporaryDirectory() as folder, patch.dict(os.environ, {"WORKBUDDY_STATE_DIR": folder}), \
                patch.object(sys, "argv", ["daily.py"]):
            for script, own, other in (("workbuddy_daily", "cn", "ai"),
                                       ("workbuddy_intl_daily", "ai", "cn")):
                native = runpy.run_path(str(NATIVE / (script + ".py")))
                s = native["requests"].Session()
                market = "https://acc-1258344699.cos.accelerate.myqcloud.com/workbuddy/expert-marketplace/expert_center.json"
                with patch.object(requests.Session, "send") as send:
                    if own == "cn":
                        s.get(market)
                    s.headers.update({"X-User-Id": "u"})
                    for target in (market, "https://www.workbuddy." + other, "https://127.0.0.1/",
                                   "https://www.workbuddy." + own + ":9999/",
                                   "https://untrusted.tencent.com/acp/bootstrap"):
                        with self.assertRaises(ValueError):
                            s.get(target)
                    s.post("https://www.workbuddy." + own)
                    self.assertFalse(send.call_args.kwargs["allow_redirects"])

    def test_global_growth_requires_credit_receipt_and_claimed_readback(self):
        for readback, delayed, expected in ((True, False, 19), (False, False, 12), (True, True, 12)):
            with self.subTest(readback=readback, delayed=delayed):
                submitted = False
                def handler(session, req, **kw):
                    nonlocal submitted
                    if req.url.endswith("/first_chat/claim"):
                        submitted = True
                        return response({"reward_credit": 7, "credit_delayed": delayed})
                    if req.url.endswith("/growth/tasks"):
                        state = "claimed" if submitted and readback else "completed"
                        return response({"tasks": [{"task_code": "first_chat", "accept_status": state,
                                                    "reward_credit": 999}]})
                    return gateway(session, req, **kw)
                results, _ = self.run_daily("global", handler)
                self.assertTrue(submitted)
                self.assertEqual(results[0]["reward"], expected)
                self.assertEqual(results[0]["done"], int(readback))
                task = next(t for t in results[0]["tasks"] if t["id"] == "growth:first_chat")
                self.assertEqual(task["reward"], 7 if expected == 19 else None)
                self.assertEqual(task["status"], "claimed" if readback else "completed")

    def test_duplicate_receipt_is_not_a_new_credit(self):
        def duplicate(session, req, **kw):
            if req.url.endswith("/daily-checkin"):
                return response({"already_claimed": True, "credit": 12})
            return gateway(session, req, **kw)
        for realm in ("cn", "global"):
            results, _ = self.run_daily(realm, duplicate)
            self.assertEqual(results[0]["status"], "success")
            self.assertIsNone(results[0]["reward"])

    def test_only_preflight_authentication_failure_expires_token(self):
        for realm in ("cn", "global"):
            for code in (401, 11140, "11-128", 10001):
                with self.subTest(realm=realm, code=code):
                    results, calls = self.run_daily(realm, lambda *a, **kw: response({}, code, 401))
                    self.assertEqual(len(calls), 1)
                    self.assertEqual(results[0]["status"], "failed")
                    self.assertEqual(results[0]["detail"], "token_expired" if code == 401 else "daily_failed")
            def unauthorized_claim(session, req, **kw):
                if req.url.endswith("/daily-checkin"):
                    return response({}, 401, 401)
                return gateway(session, req, **kw)
            results, _ = self.run_daily(realm, unauthorized_claim)
            self.assertNotEqual(results[0]["detail"], "token_expired")

    def test_cn_new_credits_require_http_and_current_receipt(self):
        examples = [(200, 0, {}, 33), (403, 0, {}, 12), (200, 1, {}, 12),
                    (200, 0, {"already_claimed": True}, 12), (200, 0, {"credit_delayed": True}, 12)]
        for http, code, flags, expected in examples:
            with self.subTest(http=http, code=code, flags=flags):
                seen = set()
                def handler(session, req, **kw):
                    path = urlsplit(req.url).path
                    if path.endswith("/buddy/visible"):
                        return response({"has_buddy": "first" in seen})
                    if path.endswith("/buddy/first"):
                        seen.add("first")
                        return response(dict(credit=5, **flags), code, http)
                    if path.endswith("/travel/status"):
                        return response({"state": "idle" if "travel" in seen else "arrived", "record_id": "1"})
                    if path.endswith("/travel/claim"):
                        seen.add("travel")
                        return response(dict(reward_credit=7, **flags), code, http)
                    if path.endswith("/growth/streak"):
                        return response({"streak": {"days": 7}})
                    if path.endswith("/growth/redeem"):
                        seen.add("redeem")
                        return response(dict(credit_granted=9, **flags), code, http)
                    return gateway(session, req, **kw)
                results, _ = self.run_daily("cn", handler)
                self.assertEqual(seen, {"first", "travel", "redeem"})
                self.assertEqual(results[0]["reward"], expected)

    def test_late_failure_preserves_checkin(self):
        for realm in ("cn", "global"):
            with self.subTest(realm=realm):
                signed = False
                def handler(session, req, **kw):
                    nonlocal signed
                    if req.url.endswith("/daily-checkin"):
                        signed = True
                    if signed and req.url.endswith("/growth/tasks"):
                        if realm == "global":
                            return response({}, 11140, 403)
                        raise OSError("private readback error")
                    return gateway(session, req, **kw)
                results, _ = self.run_daily(realm, handler)
                self.assertEqual(results[0]["status"], "success")
                self.assertEqual(results[0]["reward"], 12)
                self.assertEqual(results[0]["before"], 0)
                self.assertIsNone(results[0]["total"])

    def test_fractional_balance_not_rounded(self):
        for realm in ("cn", "global"):
            def handler(session, req, **kw):
                if req.url.endswith("/get-user-resource-summary"):
                    return response({"Packages": [{"CycleRemainCapacity": 1.75}]})
                return gateway(session, req, **kw)
            results, _ = self.run_daily(realm, handler)
            self.assertIsNone(results[0]["before"])
            self.assertIsNone(results[0]["after"])
