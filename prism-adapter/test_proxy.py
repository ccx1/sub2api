import contextlib
import hashlib
import json
import threading
import unittest
from http.server import ThreadingHTTPServer
from types import SimpleNamespace
from unittest import mock
from urllib.error import HTTPError
from urllib.request import Request, build_opener, ProxyHandler

from test_server import adapter, FakePage
import multiplex_browser


class ProxyParsingTests(unittest.TestCase):
    def test_supported_proxy_protocols_and_credentials(self):
        for scheme in ('http', 'https', 'socks5', 'socks5h'):
            expected = 'socks5' if scheme == 'socks5h' else scheme
            self.assertEqual(adapter.browser_proxy(scheme + '://[2001:db8::1]:1080'),
                             {'server': expected + '://[2001:db8::1]:1080'})
        self.assertEqual(adapter.browser_proxy('https://user%20name:p%40ss%2Fword@proxy.example:8443'),
                         {'server': 'https://proxy.example:8443', 'username': 'user name', 'password': 'p@ss/word'})

    def test_direct_is_explicit_despite_environment_proxy(self):
        with mock.patch.dict('os.environ', {'HTTP_PROXY': 'http://bad.invalid:9', 'HTTPS_PROXY': 'http://bad.invalid:9'}):
            for value in ('', 'direct'):
                self.assertEqual(adapter.browser_proxy(value), {'server': 'http://127.0.0.1:9', 'bypass': '*'})

    def test_invalid_or_unsupported_proxy_fails_without_credentials(self):
        for raw in ('ftp://private-host:21', 'http://private-host:0', 'http://private-host:65536',
                    'http://private-host:80/path', 'http://private-host:80?x=1', 'http://private-host:80#part',
                    'http://private-host:80\n', 'http://private-host', 'http://u:%0A@private-host:80',
                    'socks5://private-user:private-pass@private-host:1080',
                    'socks5h://private-user:private-pass@private-host:1080'):
            with self.subTest(raw=raw), self.assertRaises(adapter.AdapterError) as raised:
                adapter.browser_proxy(raw)
            self.assertNotIn('private-', str(raised.exception))
            self.assertTrue(raised.exception.not_submitted)


class ProxyHTTPTests(unittest.TestCase):
    def test_header_reaches_worker_and_invalid_header_does_not_dispatch(self):
        browser = mock.Mock()
        browser.run.return_value = ('proxy-request', 'ok')
        handler = type('ProxyHandler', (adapter.Handler,), {'api_key': 'fixture', 'browser_turn': browser})
        server = ThreadingHTTPServer(('127.0.0.1', 0), handler)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        opener = build_opener(ProxyHandler({}))
        url = f'http://127.0.0.1:{server.server_port}/v1/responses'
        body = json.dumps({'model': adapter.MODEL, 'input': 'hello'}).encode()
        headers = {'Authorization': 'Bearer fixture', 'X-Prism-Account-ID': '300', 'X-Prism-OAuth-Token': 'token',
                   'X-Prism-Egress-Nonce': 'a' * 64}
        for proxy in ('https://user:secret@proxy.example:443', 'direct'):
            with opener.open(Request(url, data=body, headers={**headers, 'X-Prism-Proxy-URL': proxy}), timeout=5) as response:
                self.assertEqual(response.status, 200)
                if proxy != 'direct':
                    self.assertEqual(response.headers['X-Prism-Egress-Ack'], adapter.proxy_ack('fixture', 'a' * 64, '300', proxy))
                    self.assertNotIn('secret', response.headers['X-Prism-Egress-Ack'])
            self.assertEqual(browser.run.call_args.args[-2:], (True, proxy))
        browser.reset_mock()
        with self.assertRaises(HTTPError) as raised:
            opener.open(Request(url, data=body, headers={**headers, 'X-Prism-Proxy-URL': 'file:///secret'}), timeout=5)
        self.assertEqual(raised.exception.code, 400)
        raised.exception.close()
        browser.run.assert_not_called()

        probe = {**headers, 'X-Prism-Proxy-URL': 'http://proxy.example:80', 'X-Prism-Egress-Probe': '1'}
        with opener.open(Request(url.replace('/v1/responses', '/health'), headers=probe), timeout=5) as response:
            self.assertEqual(response.headers['X-Prism-Egress-Ack'],
                             adapter.proxy_ack('fixture', 'probe:' + 'a' * 64, '300', 'http://proxy.example:80'))
        browser.run.assert_not_called()
        for change in ({'Authorization': 'Bearer wrong'}, {'X-Prism-Egress-Nonce': 'invalid'}):
            with self.assertRaises(HTTPError) as denied:
                opener.open(Request(url.replace('/v1/responses', '/health'), headers={**probe, **change}), timeout=5)
            self.assertIsNone(denied.exception.headers.get('X-Prism-Egress-Ack'))
            denied.exception.close()
        without_nonce = {key: value for key, value in probe.items() if key != 'X-Prism-Egress-Nonce'}
        with self.assertRaises(HTTPError) as missing:
            opener.open(Request(url, data=body, headers=without_nonce), timeout=5)
        self.assertEqual(missing.exception.code, 400)
        missing.exception.close()
        browser.run.assert_not_called()

    def test_ack_binds_secret_nonce_account_and_egress(self):
        expected = adapter.proxy_ack('key', 'a' * 64, '300', 'http://proxy.example:80')
        self.assertEqual(expected, '821c7aeee10ea57403b226156b20e94330ba1c83cd6fedbe879eec33821950a1')
        for args in (('other', 'a' * 64, '300', 'http://proxy.example:80'),
                     ('key', 'b' * 64, '300', 'http://proxy.example:80'),
                     ('key', 'a' * 64, '301', 'http://proxy.example:80'),
                     ('key', 'a' * 64, '300', 'http://other.example:80')):
            self.assertNotEqual(adapter.proxy_ack(*args), expected)


class ProxySessionTests(unittest.TestCase):
    def test_sync_context_rotates_when_egress_changes(self):
        contexts = []
        def new_context(**kwargs):
            context = mock.Mock()
            context.proxy = kwargs['proxy']
            context.new_page.return_value = FakePage(lambda _page: None)
            contexts.append(context)
            return context
        browser = mock.Mock(new_context=mock.Mock(side_effect=new_context))
        playwright = SimpleNamespace(chromium=SimpleNamespace(launch=lambda **_kw: browser))
        state = mock.Mock()
        turn = adapter.BrowserTurn(state, 'fixture')
        self.addCleanup(turn.close)
        request = mock.Mock(began=False)
        request.run.return_value = ('request', 'ok')
        with mock.patch.object(adapter, 'sync_playwright', lambda: contextlib.nullcontext(playwright)), \
                mock.patch.object(adapter, 'BrowserRequest', return_value=request):
            for proxy in ('http://first.example:80', 'http://first.example:80', 'http://second.example:80', 'direct'):
                turn.run('300', 'token', 'prompt', 'session', proxy_url=proxy)
        self.assertEqual(len(contexts), 3)
        self.assertEqual([c.proxy for c in contexts], [adapter.browser_proxy(p) for p in
                         ('http://first.example:80', 'http://second.example:80', 'direct')])
        contexts[0].close.assert_called_once()
        contexts[1].close.assert_called_once()
        contexts[2].close.assert_not_called()


class ProxyMultiplexTests(unittest.IsolatedAsyncioTestCase):
    async def test_context_receives_proxy_without_moving_oauth_into_headers(self):
        proxy = adapter.browser_proxy('https://user:secret@proxy.example:443')
        actor = multiplex_browser.AccountBrowser(SimpleNamespace(api=adapter), '300', 'token', proxy)
        page = mock.Mock(url=adapter.BASE + '/', add_init_script=mock.AsyncMock(), wait_for_function=mock.AsyncMock(),
                         goto=mock.AsyncMock(return_value=SimpleNamespace(status=200)))
        context = mock.Mock(add_cookies=mock.AsyncMock(), new_page=mock.AsyncMock(return_value=page), close=mock.AsyncMock())
        browser = SimpleNamespace(new_context=mock.AsyncMock(return_value=context))
        with mock.patch.object(multiplex_browser.BrowserGate, 'install', mock.AsyncMock()):
            await actor.open(browser, 'token')
        browser.new_context.assert_awaited_once_with(user_agent=adapter.USER_AGENT, service_workers='block', proxy=proxy)
        self.assertEqual(context.add_cookies.call_args.args[0][0]['value'], 'token')
        await actor.close()

    async def test_busy_egress_change_rejected_then_idle_context_rotates(self):
        engine = multiplex_browser.MultiplexBrowser(mock.Mock(), 'fixture', adapter)
        old = multiplex_browser.AccountBrowser(engine, '300', 'token', adapter.browser_proxy('http://first.example:80'))
        old.refs = 1
        old.close = mock.AsyncMock()
        old.projects['session'] = ('old-project', 0)
        engine.actors['300'] = old
        engine._browser = mock.AsyncMock(return_value=object())
        with self.assertRaises(adapter.AdapterError) as raised:
            await engine.account('300', 'token', 'http://second.example:80')
        self.assertEqual(raised.exception.status, 429)
        self.assertTrue(raised.exception.not_submitted)
        old.close.assert_not_awaited()
        same = await engine.account('300', 'token', 'http://first.example:80')
        self.assertIs(same, old)
        old.refs = 0
        with mock.patch.object(multiplex_browser.AccountBrowser, 'open', mock.AsyncMock()):
            current = await engine.account('300', 'token', 'http://second.example:80')
        old.close.assert_awaited_once()
        self.assertIsNot(current, old)
        self.assertFalse(current.projects)
        self.assertEqual(current.proxy, adapter.browser_proxy('http://second.example:80'))
        self.assertEqual(current.credential, hashlib.sha256(b'token').digest())
