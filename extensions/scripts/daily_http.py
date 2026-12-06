"""Restricted requests transport for the two native scripts."""
from types import SimpleNamespace
from urllib.parse import urlsplit

from requests import Session as RequestsSession, utils

MARKET = ("https://acc-1258344699.cos.accelerate.myqcloud.com"
          "/workbuddy/expert-marketplace/expert_center.json")


class Session(RequestsSession):
    hosts = ("www.workbuddy.cn", "www.codebuddy.cn", "copilot.tencent.com", "open.workbuddy.cn")
    market = MARKET
    sandbox = None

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
        return super().send(request, **kwargs)


class InternationalSession(Session):
    hosts = ("www.workbuddy.ai",)
    market = None


international = SimpleNamespace(Session=InternationalSession)
