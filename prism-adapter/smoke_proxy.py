"""Real Chromium, local proxy fixtures only; no OAuth or upstream requests."""
import argparse
import base64
import json
import threading
from contextlib import ExitStack
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from playwright.sync_api import Error, sync_playwright

from server import browser_proxy


def fixture(stack, *, authenticated=False):
    received = []
    expected = 'Basic ' + base64.b64encode(b'fixture-user:fixture-password').decode()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_GET(self):
            if authenticated and self.headers.get('Proxy-Authorization') != expected:
                self.send_response(407)
                self.send_header('Proxy-Authenticate', 'Basic realm="fixture"')
                self.send_header('Content-Length', '0')
                self.end_headers()
                return
            received.append(self.path)
            payload = b'proxy' if authenticated else b'direct'
            self.send_response(200)
            self.send_header('Content-Type', 'text/plain')
            self.send_header('Content-Length', str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)

    server = ThreadingHTTPServer(('127.0.0.1', 0), Handler)
    worker = threading.Thread(target=server.serve_forever, daemon=True)
    worker.start()
    stack.callback(server.server_close)
    stack.callback(server.shutdown)
    return server, received


def run(chrome):
    with ExitStack() as stack:
        origin, direct_hits = fixture(stack)
        proxy, proxy_hits = fixture(stack, authenticated=True)
        target = f'http://127.0.0.1:{origin.server_port}/fixture'
        selected = f'http://fixture-user:fixture-password@127.0.0.1:{proxy.server_port}'
        playwright = stack.enter_context(sync_playwright())
        browser = playwright.chromium.launch(executable_path=chrome, headless=True,
                                              chromium_sandbox=True, proxy=browser_proxy(selected))
        stack.callback(browser.close)
        routed = browser.new_context(proxy=browser_proxy(selected))
        stack.callback(routed.close)
        page = routed.new_page()
        response = page.goto(target, wait_until='domcontentloaded', timeout=10000)
        assert response and response.status == 200 and page.locator('body').inner_text() == 'proxy'
        assert proxy_hits and not direct_hits, 'selected egress bypassed its proxy'

        direct = browser.new_context(proxy=browser_proxy('direct'))
        stack.callback(direct.close)
        page = direct.new_page()
        response = page.goto(target, wait_until='domcontentloaded', timeout=10000)
        assert response and response.status == 200 and page.locator('body').inner_text() == 'direct'
        assert direct_hits, 'explicit direct inherited the browser proxy'

        with ThreadingHTTPServer(('127.0.0.1', 0), BaseHTTPRequestHandler) as closed:
            unavailable = closed.server_port
        broken = browser.new_context(proxy=browser_proxy(f'http://127.0.0.1:{unavailable}'))
        stack.callback(broken.close)
        before = len([path for path in direct_hits if path == '/no-fallback'])
        try:
            broken.new_page().goto(target.replace('/fixture', '/no-fallback'), timeout=10000)
        except Error:
            pass
        else:
            raise AssertionError('unavailable account proxy unexpectedly succeeded')
        assert len([path for path in direct_hits if path == '/no-fallback']) == before
        print(json.dumps({'proxy_auth': 'ok', 'explicit_direct': 'ok', 'no_direct_fallback': 'ok'}))


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--chrome', required=True)
    run(parser.parse_args().chrome)
