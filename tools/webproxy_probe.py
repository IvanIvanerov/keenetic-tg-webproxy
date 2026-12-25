#!/usr/bin/env python3
"""End-to-end probe for the Telegram WEB proxy relay through KeenDNS.

Derives the bridge capability from the hostname and profile secret, loads the
bridge page, creates a relay session, opens a WebSocket carrier, and sends a
real MTProto req_pq_multi through a logical stream to the local MTProto backend.

Usage: webproxy_probe.py HOST SECRET_HEX [DC_IDX ...]
SECRET_HEX is the full client-facing proxy secret, i.e. "dd" plus the 32-hex
backend secret (the value shown by install.sh). Pass "-" to read it from stdin.
HOST must serve HTTPS on port 443 and expose the WEB proxy relay.
DC_IDX is signed: -2 means DC2 media.

Requires: python3 with the cryptography package (e.g. python3-cryptography).
"""
import base64
import hashlib
import hmac
import http.client
import json
import os
import re
import secrets
import socket
import ssl
import struct
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import mtproto_probe as mp  # noqa: E402

FRAME_OPEN = 0x01
FRAME_DATA = 0x02
FRAME_CLOSE = 0x03
FRAME_WINDOW = 0x04
FRAME_PING = 0x05
FRAME_PONG = 0x06
FRAME_HELLO = 0x10
FRAME_WELCOME = 0x11
FRAME_BYE = 0x1F


def encode_frame(ftype, stream_id, payload=b""):
    return bytes([ftype, (stream_id >> 16) & 0xFF, (stream_id >> 8) & 0xFF,
                  stream_id & 0xFF]) + struct.pack(">I", len(payload)) + payload


def parse_frames(data):
    out = []
    while data:
        if len(data) < 8:
            raise ValueError("short frame header")
        ftype = data[0]
        stream_id = (data[1] << 16) | (data[2] << 8) | data[3]
        length = struct.unpack_from(">I", data, 4)[0]
        if len(data) < 8 + length:
            raise ValueError("short frame payload")
        out.append((ftype, stream_id, data[8:8 + length]))
        data = data[8 + length:]
    return out


def derive_capability(host, secret_hex):
    secret = bytes.fromhex(secret_hex)
    msg = ("tdesktop-web-proxy-bridge-v1\n" + host).encode()
    digest = hmac.new(secret, msg, hashlib.sha256).digest()
    return base64.urlsafe_b64encode(digest).rstrip(b"=").decode()


def https_request(host, method, path, headers=None, body=None, timeout=40):
    ctx = ssl.create_default_context()
    conn = http.client.HTTPSConnection(host, 443, context=ctx, timeout=timeout)
    try:
        conn.request(method, path, body=body, headers=headers or {})
        resp = conn.getresponse()
        data = resp.read()
        return resp.status, dict(resp.getheaders()), data
    finally:
        conn.close()


def ws_connect(host, path, subprotocol, timeout=20):
    ctx = ssl.create_default_context()
    raw = socket.create_connection((host, 443), timeout=timeout)
    sock = ctx.wrap_socket(raw, server_hostname=host)
    sock.settimeout(timeout)
    key = base64.b64encode(secrets.token_bytes(16)).decode()
    req = (
        f"GET {path} HTTP/1.1\r\n"
        f"Host: {host}\r\n"
        "Upgrade: websocket\r\n"
        "Connection: Upgrade\r\n"
        f"Sec-WebSocket-Key: {key}\r\n"
        "Sec-WebSocket-Version: 13\r\n"
        f"Sec-WebSocket-Protocol: {subprotocol}\r\n"
        f"Origin: https://{host}\r\n"
        "\r\n"
    )
    sock.sendall(req.encode())
    buf = b""
    while b"\r\n\r\n" not in buf:
        chunk = sock.recv(4096)
        if not chunk:
            raise RuntimeError("connection closed during WebSocket handshake")
        buf += chunk
    head, rest = buf.split(b"\r\n\r\n", 1)
    lines = head.decode("latin1").split("\r\n")
    status = lines[0]
    headers = {}
    for line in lines[1:]:
        if ":" in line:
            k, v = line.split(":", 1)
            headers[k.strip().lower()] = v.strip()
    if " 101 " not in status + " ":
        raise RuntimeError(f"WebSocket handshake failed: {status} {headers}")
    if headers.get("sec-websocket-protocol") != subprotocol:
        raise RuntimeError(
            f"subprotocol mismatch: got {headers.get('sec-websocket-protocol')!r}")
    return sock, rest


def ws_send(sock, opcode, payload):
    mask = secrets.token_bytes(4)
    header = bytearray([0x80 | opcode])
    n = len(payload)
    if n < 126:
        header.append(0x80 | n)
    elif n < 65536:
        header.append(0x80 | 126)
        header += struct.pack(">H", n)
    else:
        header.append(0x80 | 127)
        header += struct.pack(">Q", n)
    header += mask
    masked = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
    sock.sendall(bytes(header) + masked)


def recv_exact(sock, buf, n):
    while len(buf) < n:
        chunk = sock.recv(65536)
        if not chunk:
            raise RuntimeError("WebSocket closed")
        buf += chunk
    return buf[:n], buf[n:]


def ws_recv(sock, buf):
    while True:
        head, buf = recv_exact(sock, buf, 2)
        b0, b1 = head[0], head[1]
        fin = bool(b0 & 0x80)
        opcode = b0 & 0x0F
        masked = bool(b1 & 0x80)
        length = b1 & 0x7F
        if length == 126:
            ext, buf = recv_exact(sock, buf, 2)
            length = struct.unpack(">H", ext)[0]
        elif length == 127:
            ext, buf = recv_exact(sock, buf, 8)
            length = struct.unpack(">Q", ext)[0]
        if masked:
            mask, buf = recv_exact(sock, buf, 4)
        else:
            mask = None
        payload, buf = recv_exact(sock, buf, length)
        if mask:
            payload = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
        if opcode == 0x9:  # ping
            ws_send(sock, 0xA, payload)
            continue
        if opcode == 0xA:  # pong
            continue
        if opcode == 0x8:  # close
            raise RuntimeError("WebSocket closed by peer")
        if opcode in (0x1, 0x2):
            if not fin:
                raise RuntimeError("fragmented WebSocket message unsupported")
            return payload, buf


def probe_dc(host, sock, buf, stream_id, secret_hex, dc_idx, timeout=20):
    secret = bytes.fromhex(secret_hex)
    key = secret[1:17] if len(secret) >= 17 and secret[0] in (0xdd, 0xee) else secret
    hs, enc, dec = mp.make_handshake(key, dc_idx)
    req = mp.make_req()
    nonce = bytes(req[28:44])
    wire_req = enc.update(bytes(req))
    batch = encode_frame(FRAME_OPEN, stream_id) + encode_frame(
        FRAME_DATA, stream_id, hs + wire_req)
    ws_send(sock, 0x2, batch)

    plain = b""
    deadline = time.time() + timeout
    while time.time() < deadline:
        msg, buf = ws_recv(sock, buf)
        for ftype, sid, payload in parse_frames(msg):
            if ftype == FRAME_DATA and sid == stream_id:
                plain += dec.update(payload)
                if len(plain) >= 4:
                    flen = struct.unpack_from("<I", plain, 0)[0]
                    if len(plain) >= 4 + flen:
                        body_len = struct.unpack_from("<I", plain, 20)[0]
                        ctor = struct.unpack_from("<I", plain, 24)[0]
                        ok = (
                            plain[4:12] == b"\0" * 8
                            and len(plain) >= 24 + body_len
                            and len(plain) - (24 + body_len) < 16
                            and ctor == mp.RES_PQ
                            and plain[28:44] == nonce
                        )
                        ws_send(sock, 0x2, encode_frame(FRAME_CLOSE, stream_id))
                        return ok, f"resPQ {'OK' if ok else 'BAD'} ({len(plain)}B)"
            elif ftype == FRAME_CLOSE and sid == stream_id:
                return False, "stream closed by relay"
            elif ftype == FRAME_BYE:
                return False, "session closed by relay"
    return False, "timeout waiting for resPQ"


def read_secret(value):
    if value == "-":
        value = sys.stdin.readline()
    value = value.strip().lower()
    try:
        raw = bytes.fromhex(value)
    except ValueError:
        raise SystemExit("secret must be hexadecimal")
    if len(raw) != 17 or raw[0] != 0xDD:
        raise SystemExit("secret must be dd followed by 32 hex characters")
    return value


def main():
    if len(sys.argv) < 3:
        print(__doc__)
        sys.exit(2)
    host = sys.argv[1]
    secret_hex = read_secret(sys.argv[2])
    dcs = [int(x) for x in sys.argv[3:]] or [2]
    cap = derive_capability(host, secret_hex)

    status, headers, body = https_request(host, "GET", "/?bridge=" + cap)
    if status != 200:
        print(f"bridge GET failed: HTTP {status}")
        sys.exit(1)
    m = re.search(rb'bootstrap="([A-Za-z0-9_-]{43})"', body)
    if not m:
        print("bridge page did not contain a bootstrap token")
        sys.exit(1)
    bootstrap = m.group(1).decode()
    carrier_match = re.search(rb'carrierMode="([^"]+)"', body)
    carrier = carrier_match.group(1).decode() if carrier_match else "?"
    print(f"bridge page OK ({len(body)}B, carrier={carrier})")

    hello = encode_frame(FRAME_HELLO, 0, b"\x01")
    status, headers, body = https_request(
        host, "POST", "/api/v1/session",
        headers={
            "Authorization": "Bearer " + bootstrap,
            "Content-Type": "application/octet-stream",
        },
        body=hello,
    )
    if status != 200:
        print(f"session create failed: HTTP {status} {body[:200]!r}")
        sys.exit(1)
    session = headers.get("X-Session-Token") or headers.get("x-session-token")
    mode = headers.get("X-Carrier-Mode") or headers.get("x-carrier-mode")
    if not session:
        print("session create returned no token")
        sys.exit(1)
    frames = parse_frames(body)
    if not frames or frames[0][0] != FRAME_WELCOME:
        print(f"unexpected WELCOME body: {frames!r}")
        sys.exit(1)
    print(f"session OK (carrier={mode})")

    if mode == "websocket":
        sock, buf = ws_connect(host, "/api/v1/ws", "tproxy-v1." + session)
        print("websocket carrier OK")
        failed = 0
        for i, dc in enumerate(dcs, start=1):
            try:
                ok, detail = probe_dc(host, sock, buf, i, secret_hex, dc)
            except Exception as exc:
                ok, detail = False, f"{type(exc).__name__}: {exc}"
            print(f"DC {dc:>4} {host}:443: {'OK' if ok else 'FAIL'}  {detail}")
            failed += not ok
        try:
            ws_send(sock, 0x8, b"")
        except Exception:
            pass
        sock.close()
        sys.exit(1 if failed else 0)

    print(f"unsupported carrier mode for this probe: {mode}")
    sys.exit(1)


if __name__ == "__main__":
    main()
