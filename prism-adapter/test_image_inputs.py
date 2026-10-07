import base64
import io
import socket
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from PIL import Image
import image_inputs as images


def picture(fmt='PNG'):
    output = io.BytesIO()
    Image.new('RGB', (2, 2), (40, 90, 150)).save(output, format=fmt)
    return output.getvalue()


def uri(raw, mime='image/png'):
    return 'data:' + mime + ';base64,' + base64.b64encode(raw).decode('ascii')


def address(ip='93.184.216.34', port=443):
    family = socket.AF_INET6 if ':' in ip else socket.AF_INET
    return (family, socket.SOCK_STREAM, socket.IPPROTO_TCP, '', (ip, port))


class FakeSocket:
    def __init__(self, response):
        self.response, self.sent, self.targets = response, [], []
        self.closed = False

    def settimeout(self, timeout):
        self.timeout = timeout

    def connect(self, target):
        self.targets.append(target)

    def sendall(self, data):
        self.sent.append(data)

    def makefile(self, mode):
        return io.BytesIO(self.response)

    def close(self):
        self.closed = True

    def shutdown(self, how):
        self.closed = True


def response(raw, status='200 OK', headers=None):
    if headers is None:
        headers = ['Content-Type: image/png', 'Content-Length: ' + str(len(raw))]
    return ('HTTP/1.1 ' + status + '\r\n' + '\r\n'.join(headers) + '\r\n\r\n').encode() + raw


class ImageValidationTests(unittest.TestCase):
    def test_real_raster_data_and_digest(self):
        for mime, fmt in images.MIME_FORMATS.items():
            raw = picture(fmt)
            self.assertEqual(images.resolve(uri(raw, mime)), (raw, mime))
            self.assertEqual(len(images.digest(raw)), 64)

    def test_local_files_disabled_by_default_and_opt_in_bounded(self):
        with tempfile.TemporaryDirectory() as directory:
            file = Path(directory) / 'fixture.png'
            raw = picture()
            file.write_bytes(raw)
            with self.assertRaises(images.ImageReferenceError):
                images.resolve(str(file))
            self.assertEqual(images.resolve(str(file), allow_local=True), (raw, 'image/png'))
            with mock.patch.object(images, 'MAX_IMAGE_BYTES', 4):
                with self.assertRaises(images.ImageReferenceError):
                    images.resolve(str(file), allow_local=True)

    def test_size_rejected_before_base64_decode(self):
        with mock.patch.object(images, 'MAX_IMAGE_BYTES', 12), mock.patch.object(images.base64, 'b64decode') as decode:
            with self.assertRaises(images.ImageReferenceError):
                images.resolve('data:image/png;base64,' + 'A' * 17)
            decode.assert_not_called()

    def test_invalid_data_mime_dimensions_and_animation(self):
        raw = picture()
        invalid = [uri(b'not an image'), uri(raw, 'image/jpeg'), uri(raw[:-12]),
                   'data:image/png;base64,@@', 'data:image/svg+xml;base64,PHN2Zz4=',
                   'data:image/png,plain', uri(b'')]
        for value in invalid:
            with self.subTest(value=value[:35]), self.assertRaises(images.ImageReferenceError):
                images.resolve(value)
        with mock.patch.object(images, 'MAX_IMAGE_PIXELS', 3):
            with self.assertRaises(images.ImageReferenceError):
                images.resolve(uri(raw))
        animated = io.BytesIO()
        first, second = Image.new('RGB', (2, 2), 'red'), Image.new('RGB', (2, 2), 'blue')
        first.save(animated, format='GIF', save_all=True, append_images=[second], duration=20)
        with self.assertRaises(images.ImageReferenceError):
            images.resolve(uri(animated.getvalue(), 'image/gif'))

    def test_bad_timeout_and_reference_types(self):
        for value in (None, {}, [], '', 1):
            with self.assertRaises(images.ImageReferenceError):
                images.resolve(value)
        for timeout in (0, -1, 31, True, float('nan'), '1'):
            with self.assertRaises(images.ImageReferenceError):
                images.resolve(uri(picture()), timeout=timeout)


class DownloadBoundaryTests(unittest.TestCase):
    def test_private_mixed_and_translated_addresses_never_connect(self):
        for ip in ('127.0.0.1', '10.0.0.1', '172.16.0.1', '192.168.1.1', '169.254.169.254',
                   '100.64.0.1', '0.0.0.0', '224.0.0.1', '::1', 'fc00::1', 'fe80::1',
                   '::ffff:127.0.0.1', '64:ff9b::7f00:1', '2002:7f00:1::'):
            with self.subTest(ip=ip), mock.patch.object(socket, 'getaddrinfo', return_value=[address(), address(ip)]), \
                    mock.patch.object(socket, 'socket') as connect:
                with self.assertRaises(images.ImageReferenceError):
                    images.resolve('https://fixture.example/p.png')
                connect.assert_not_called()

    def test_credential_fragment_port_and_control_urls_never_resolve(self):
        for url in ('https://user:pass@fixture.example/p.png', 'https://fixture.example/p#fragment',
                    'http://fixture.example:8443/p', 'https://fixture.example/\r\nx',
                    'http://[fe80::1%eth0]/p', 'https://fixture.example\\@evil.example/p'):
            with self.subTest(url=url), mock.patch.object(socket, 'getaddrinfo') as dns:
                with self.assertRaises(images.ImageReferenceError):
                    images.resolve(url)
                dns.assert_not_called()

    def test_http_dns_pinning_bypasses_environment_proxies_and_never_re_resolves(self):
        raw = picture()
        sock = FakeSocket(response(raw))
        with mock.patch.object(socket, 'getaddrinfo', side_effect=[[address(port=80)], [address('127.0.0.1', 80)]]) as dns, \
                mock.patch.object(socket, 'socket', return_value=sock), \
                mock.patch.dict('os.environ', {'HTTP_PROXY': 'http://127.0.0.1:9', 'ALL_PROXY': 'http://127.0.0.1:9'}):
            self.assertEqual(images.resolve('http://fixture.example/p.png'), (raw, 'image/png'))
            self.assertEqual(dns.call_count, 1)
        self.assertEqual(sock.targets, [('93.184.216.34', 80)])
        request = b''.join(sock.sent)
        self.assertIn(b'GET /p.png HTTP/1.1', request)
        self.assertIn(b'Host: fixture.example', request)
        self.assertNotIn(b'Authorization', request)
        self.assertTrue(sock.closed)

    def test_https_pins_address_but_keeps_host_for_certificate_verification(self):
        raw = picture()
        sock = FakeSocket(response(raw))
        tls = mock.Mock(wrap_socket=mock.Mock(return_value=sock))
        with mock.patch.object(socket, 'getaddrinfo', return_value=[address()]) as dns, \
                mock.patch.object(socket, 'socket', return_value=sock), \
                mock.patch.object(images.ssl, 'create_default_context', return_value=tls):
            self.assertEqual(images.resolve('https://fixture.example/p.png'), (raw, 'image/png'))
        self.assertEqual(dns.call_count, 1)
        tls.wrap_socket.assert_called_once_with(sock, server_hostname='fixture.example')
        self.assertEqual(sock.targets, [('93.184.216.34', 443)])

    def test_redirect_compression_large_and_ambiguous_responses_fail_closed(self):
        raw = picture()
        cases = [response(b'', '302 Found', ['Location: http://127.0.0.1/private']),
                 response(raw, headers=['Content-Type: image/png', 'Content-Encoding: gzip']),
                 response(raw, headers=['Content-Type: text/html']),
                 response(raw, headers=['Content-Type: image/png', 'Content-Length: 999999999']),
                 response(raw, headers=['Content-Type: image/png', 'Content-Length: 1', 'Content-Length: 2']),
                 response(raw, headers=['Content-Type: image/png', 'Content-Length: 1', 'Transfer-Encoding: chunked']),
                 response(raw, headers=['Content-Type: image/png', 'Transfer-Encoding: gzip']),
                 response(raw, headers=['Content-Type: image/png', 'Content-Type: image/jpeg']),
                 response(raw, headers=['Content-Type: image/png', 'Content-Length: ' + str(len(raw) + 1)])]
        for case in cases:
            with self.subTest(headers=case[:120]), mock.patch.object(socket, 'getaddrinfo', return_value=[address(port=80)]) as dns, \
                    mock.patch.object(socket, 'socket', return_value=FakeSocket(case)) as connect:
                with self.assertRaises(images.ImageReferenceError):
                    images.resolve('http://fixture.example/p.png')
                self.assertEqual(dns.call_count, 1)
                self.assertEqual(connect.call_count, 1)

    def test_streamed_length_budget_and_deadline_close_socket(self):
        sock = FakeSocket(response(picture(), headers=['Content-Type: image/png']))
        with mock.patch.object(socket, 'getaddrinfo', return_value=[address(port=80)]), \
                mock.patch.object(socket, 'socket', return_value=sock), \
                mock.patch.object(images, 'MAX_IMAGE_BYTES', 12):
            with self.assertRaises(images.ImageReferenceError):
                images.resolve('http://fixture.example/p.png')
        connection = images._PinnedConnection('fixture.example', 80, address(port=80), False, 1)
        connection.transport = sock
        connection.sock = None  # response detached the socket before body read
        connection.expire()
        self.assertTrue(sock.closed)
        self.assertTrue(connection.cancelled.is_set())


if __name__ == '__main__':
    unittest.main()
