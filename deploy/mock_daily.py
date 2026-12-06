#!/usr/bin/python3
"""Isolated acceptance only. Exercise the installed entry and native mains offline."""
import runpy
import socket
import sys
import time

def offline(*args, **kwargs):
    raise AssertionError("network not allowed in Daily fixture")

socket.socket.connect = socket.socket.connect_ex = offline
sys.path[:0] = ["/app/third_party/workbuddy_daily/deps", "/app/data"]
from test_daily import gateway, requests

requests.Session.send = gateway
time.sleep = lambda *_: None
sys.argv = sys.argv[-2:]
assert sys.argv[0] == "scripts/daily.py"
runpy.run_path(sys.argv[0], run_name="__main__")
