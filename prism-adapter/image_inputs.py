"""Bounded image preparation. This module does not enable Prism image uploads."""
import base64
import binascii
import hashlib
import http.client
import io
import ipaddress
import socket
import ssl
import threading
import warnings
from pathlib import Path
from urllib.parse import unquote, urlsplit

MAX_IMAGE_BYTES = 12 * 1024 * 1024
MAX_IMAGE_PIXELS = 16_000_000
MAX_IMAGE_SIDE = 8192
MIME_FORMATS = {'image/png': 'PNG', 'image/jpeg': 'JPEG',
                'image/gif': 'GIF', 'image/webp': 'WEBP'}
UNSAFE_IPV6 = tuple(ipaddress.ip_network(value) for value in (
    '64:ff9b::/96', '64:ff9b:1::/48', '2002::/16', '2001::/32'))


class ImageReferenceError(ValueError):
    pass


def _valid_image(raw, mime):
    if not raw or len(raw) > MAX_IMAGE_BYTES:
        raise ImageReferenceError('image is empty or exceeds 12 MiB')
    if mime not in MIME_FORMATS:
        raise ImageReferenceError('unsupported image MIME type')
    # Pillow parses only four raster formats; never pass SVG or arbitrary files.
    from PIL import Image, UnidentifiedImageError
    try:
        with warnings.catch_warnings():
            warnings.simplefilter('error', Image.DecompressionBombWarning)
            with Image.open(io.BytesIO(raw), formats=list(MIME_FORMATS.values())) as image:
                width, height = image.size
                if (image.format != MIME_FORMATS[mime] or width <= 0 or height <= 0
                        or max(width, height) > MAX_IMAGE_SIDE or width * height > MAX_IMAGE_PIXELS
                        or getattr(image, 'n_frames', 1) != 1):
                    raise ImageReferenceError('image MIME, dimensions or animation are unsupported')
                image.verify()
            with Image.open(io.BytesIO(raw), formats=list(MIME_FORMATS.values())) as image:
                image.load()
    except (OSError, ValueError, SyntaxError, UnidentifiedImageError,
            Image.DecompressionBombError, Image.DecompressionBombWarning):
        raise ImageReferenceError('invalid or unsupported image data') from None
    return raw, mime


def _public_address(address):
    ip = ipaddress.ip_address(address)
    if not ip.is_global or ip.is_multicast:
        return False
    if isinstance(ip, ipaddress.IPv6Address):
        if ip.ipv4_mapped is not None:
            return _public_address(str(ip.ipv4_mapped))
        return not any(ip in subnet for subnet in UNSAFE_IPV6)
    return True


def _target(reference):
    if len(reference) > 8192 or any(ord(c) < 33 or ord(c) == 127 for c in reference):
        raise ImageReferenceError('invalid image URL')
    try:
        parsed = urlsplit(reference)
        if (parsed.scheme not in ('http', 'https') or not parsed.hostname
                or parsed.username is not None or parsed.password is not None
                or parsed.fragment or '%' in parsed.hostname or '\\' in reference):
            raise ValueError('invalid URL')
        port = parsed.port or (443 if parsed.scheme == 'https' else 80)
        if port not in (80, 443):
            raise ValueError('unsupported port')
        host = parsed.hostname.encode('idna').decode('ascii')
        addresses = socket.getaddrinfo(host, port, type=socket.SOCK_STREAM)
        if not addresses or len(addresses) > 16 or any(
                not _public_address(item[4][0]) for item in addresses):
            raise ValueError('non-public address')
    except (ValueError, OSError, UnicodeError):
        raise ImageReferenceError('image URL must resolve exclusively to public addresses') from None
    return parsed, host, port, addresses[0]


class _PinnedConnection(http.client.HTTPConnection):
    def __init__(self, host, port, target, secure, timeout):
        super().__init__(host, port, timeout=timeout)
        self.target, self.secure = target, secure
        self.cancelled = threading.Event()
        self.transport = None

    def connect(self):
        family, kind, protocol, _, address = self.target
        sock = socket.socket(family, kind, protocol)
        self.sock = self.transport = sock
        try:
            sock.settimeout(self.timeout)
            if self.cancelled.is_set():
                raise TimeoutError('download deadline')
            sock.connect(address)
            if self.secure:
                self.sock = self.transport = ssl.create_default_context().wrap_socket(sock, server_hostname=self.host)
        except BaseException:
            sock.close()
            raise

    def expire(self):
        self.cancelled.set()
        # HTTPConnection detaches self.sock when the response says Connection:
        # close. Retain the transport so the deadline still bounds body reads.
        sock = self.transport
        if sock is not None:
            try:
                sock.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass
            sock.close()


def _read_response(response):
    if response.status != 200:
        raise ImageReferenceError('image download must return 200 without redirects')
    if response.headers.get('Content-Encoding', 'identity').lower() != 'identity':
        raise ImageReferenceError('compressed image HTTP responses are unsupported')
    content_types = response.headers.get_all('Content-Type', [])
    lengths = response.headers.get_all('Content-Length', [])
    transfer = response.headers.get_all('Transfer-Encoding', [])
    if (len(content_types) != 1 or len(lengths) > 1 or len(transfer) > 1
            or (transfer and (lengths or transfer[0].lower() != 'chunked'))):
        raise ImageReferenceError('ambiguous image response headers')
    mime = content_types[0].split(';', 1)[0].strip().lower()
    if mime not in MIME_FORMATS:
        raise ImageReferenceError('unsupported image MIME type')
    if lengths and (not lengths[0].isdecimal() or not 0 < int(lengths[0]) <= MAX_IMAGE_BYTES):
        raise ImageReferenceError('image exceeds the byte budget')
    raw = response.read(MAX_IMAGE_BYTES + 1)
    if lengths and len(raw) != int(lengths[0]):
        raise ImageReferenceError('incomplete image response')
    return raw, mime


def _download(reference, timeout):
    parsed, host, port, address = _target(reference)
    connection = _PinnedConnection(host, port, address, parsed.scheme == 'https', timeout)
    deadline = threading.Timer(timeout, connection.expire)
    deadline.daemon = True
    deadline.start()
    try:
        path = parsed.path or '/'
        if parsed.query:
            path += '?' + parsed.query
        # Direct sockets use the already checked address. No proxy, cookies,
        # credentials, redirects or second DNS resolution are involved.
        connection.request('GET', path, headers={'Accept': ', '.join(MIME_FORMATS),
                                                'Accept-Encoding': 'identity', 'Connection': 'close'})
        with connection.getresponse() as response:
            return _read_response(response)
    except (OSError, ValueError, http.client.HTTPException):
        raise ImageReferenceError('image download failed or was rejected') from None
    finally:
        deadline.cancel()
        connection.close()


def _data_uri(reference):
    if len(reference) > 128 + 4 * ((MAX_IMAGE_BYTES + 2) // 3):
        raise ImageReferenceError('image data exceeds the encoded byte budget')
    header, separator, encoded = reference.partition(',')
    if not separator or not header.endswith(';base64') or header[5:-7] not in MIME_FORMATS:
        raise ImageReferenceError('image data must declare a supported base64 MIME type')
    if len(encoded) > 4 * ((MAX_IMAGE_BYTES + 2) // 3):
        raise ImageReferenceError('image data exceeds the encoded byte budget')
    try:
        return base64.b64decode(encoded, validate=True), header[5:-7]
    except (ValueError, binascii.Error):
        raise ImageReferenceError('invalid image base64') from None


def _local(reference):
    path = Path(unquote(reference.removeprefix('file://')))
    extensions = {'.png': 'image/png', '.jpg': 'image/jpeg', '.jpeg': 'image/jpeg',
                  '.webp': 'image/webp', '.gif': 'image/gif'}
    mime = extensions.get(path.suffix.lower())
    try:
        if mime is None or not path.is_file() or path.stat().st_size > MAX_IMAGE_BYTES:
            raise ImageReferenceError('local image path is invalid or too large')
        with path.open('rb') as file:
            return file.read(MAX_IMAGE_BYTES + 1), mime
    except OSError:
        raise ImageReferenceError('local image cannot be read') from None


def resolve(reference, *, allow_local=False, timeout=15):
    if not isinstance(reference, str) or not reference:
        raise ImageReferenceError('image reference is required')
    if isinstance(timeout, bool) or not isinstance(timeout, (int, float)) or not 0 < timeout <= 30:
        raise ImageReferenceError('image timeout must be within 30 seconds')
    if reference.startswith('data:'):
        raw, mime = _data_uri(reference)
    elif reference.startswith(('http://', 'https://')):
        raw, mime = _download(reference, timeout)
    elif allow_local:
        raw, mime = _local(reference)
    else:
        raise ImageReferenceError('local image references are disabled')
    return _valid_image(raw, mime)


def digest(raw):
    return hashlib.sha256(raw).hexdigest()
