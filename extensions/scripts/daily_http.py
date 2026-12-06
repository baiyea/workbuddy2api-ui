"""Restricted requests transport for the two native scripts."""
from types import SimpleNamespace
from urllib.parse import urlsplit

from requests import Session as RequestsSession, utils
from daily import delayed_credit

MARKET = ("https://acc-1258344699.cos.accelerate.myqcloud.com"
          "/workbuddy/expert-marketplace/expert_center.json")


class Session(RequestsSession):
    hosts = ("www.workbuddy.cn", "www.codebuddy.cn", "copilot.tencent.com", "open.workbuddy.cn")
    market = MARKET
    sandbox = None
    inspect_only = False
    read_failed = False

    def __init__(self):
        super().__init__()
        self.trust_env = False

    def send(self, request, **kwargs):
        url = urlsplit(request.url)
        if url.scheme != "https" or url.port not in (None, 443) or url.username is not None:
            raise ValueError("HTTPS required")
        if url.hostname not in self.hosts:
            public = (request.url == self.market and request.method == "GET" and not request.body
                      and all(h.lower() in ("user-agent", "accept", "accept-encoding", "connection")
                              for h in request.headers))
            # The native app workflow validates the returned sandbox domain and
            # delegates a single bootstrap URL with a separate session token.
            delegated = (request.method == "POST"
                         and self.sandbox == (request.url, request.headers.get("Authorization")))
            if not public and not delegated:
                raise ValueError("untrusted destination")
        kwargs.update(verify=True, allow_redirects=False)
        if not self.inspect_only:
            return super().send(request, **kwargs)
        # Fail closed even if a future upstream reader starts issuing actions.
        task_read = request.method == "GET" and not request.body and url.path in (
            "/activity/growth/tasks", "/v2/activity/growth/tasks", "/portal/activity/tasks")
        sign_read = (request.method == "POST" and request.body in (b"{}", "{}")
                     and url.path in ("/v2/billing/meter/checkin-activity-status",
                                      "/billing/meter/checkin-activity-status"))
        if url.hostname not in self.hosts or not (task_read or sign_read):
            raise ValueError("not a task query")
        kwargs["timeout"] = 8
        try:
            response = super().send(request, **kwargs)
            payload = response.json()
            data = payload.get("data")
            if (response.status_code != 200 or str(payload.get("code")) not in ("0", "200")
                    or delayed_credit(payload) or not isinstance(data, dict)
                    or (task_read and (delayed_credit(data) or not isinstance(data.get("tasks"), list)))):
                raise ValueError("unconfirmed task query")
            return response
        except Exception:
            Session.read_failed = True
            raise


class InternationalSession(Session):
    hosts = ("www.workbuddy.ai",)
    market = None


international = SimpleNamespace(Session=InternationalSession)
