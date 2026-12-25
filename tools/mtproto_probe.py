#!/usr/bin/env python3
"""Direct MTProto probe for a running tg-ws-proxy-rs (or the LAN ingress port).

Sends a real req_pq_multi through the proxy and verifies Telegram's resPQ reply.
Usage: mtproto_probe.py HOST PORT SECRET_HEX [DC_IDX ...]
SECRET_HEX is the 32-hex backend secret (a leading "dd" is accepted). Pass "-"
to read the secret from stdin instead of the process list.
DC_IDX is signed: -2 means DC2 media.

Requires: python3 with the cryptography package (e.g. python3-cryptography).
"""
import hashlib
import os
import secrets
import socket
import struct
import sys
import time

from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes

RES_PQ = 0x05162463
REQ_PQ_MULTI = 0xBE7E8EF1
RESERVED_STARTS = [b"HEAD", b"POST", b"GET ", b"\xee" * 4, b"\xdd" * 4, b"\x16\x03\x01\x02"]


def make_handshake(secret_key: bytes, dc_idx: int):
    proto = bytes.fromhex("dddddddd")
    dc = struct.pack("<h", dc_idx)
    while True:
        raw = bytearray(os.urandom(64))
        if raw[0] == 0xEF or bytes(raw[:4]) in RESERVED_STARTS or raw[4:8] == b"\0\0\0\0":
            continue
        key = hashlib.sha256(bytes(raw[8:40]) + secret_key).digest()
        iv = bytes(raw[40:56])
        enc_ctx = Cipher(algorithms.AES(key), modes.CTR(iv)).encryptor()
        keystream = enc_ctx.update(b"\0" * 64)
        hs = bytearray(raw)
        for i in range(4):
            hs[56 + i] = proto[i] ^ keystream[56 + i]
        for i in range(2):
            hs[60 + i] = dc[i] ^ keystream[60 + i]
        rev = bytes(raw[8:56])[::-1]
        dec_key = hashlib.sha256(rev[:32] + secret_key).digest()
        dec_iv = rev[32:48]
        dec = Cipher(algorithms.AES(dec_key), modes.CTR(dec_iv)).decryptor()
        return bytes(hs), enc_ctx, dec


def make_req():
    frame = bytearray(44)
    struct.pack_into("<I", frame, 0, len(frame) - 4)
    now = time.time()
    sec = int(now)
    frac = int((now - sec) * (1 << 32)) & 0xFFFFFFFF
    msg_id = ((sec << 32) | (frac & ~3)) & 0xFFFFFFFFFFFFFFFF
    struct.pack_into("<Q", frame, 12, msg_id)
    struct.pack_into("<I", frame, 20, 20)
    struct.pack_into("<I", frame, 24, REQ_PQ_MULTI)
    frame[28:44] = secrets.token_bytes(16)
    return frame


def recv_exact(sock, n):
    buf = b""
    while len(buf) < n:
        chunk = sock.recv(n - len(buf))
        if not chunk:
            break
        buf += chunk
    return buf


def probe(host, port, secret_hex, dc_idx, timeout=20):
    secret = bytes.fromhex(secret_hex)
    key = secret[1:17] if len(secret) >= 17 and secret[0] in (0xdd, 0xee) else secret
    t0 = time.time()
    hs, enc, dec = make_handshake(key, dc_idx)
    req = make_req()
    nonce = bytes(req[28:44])
    wire_req = enc.update(bytes(req))
    try:
        s = socket.create_connection((host, port), timeout=10)
        s.settimeout(timeout)
        s.sendall(hs + wire_req)
        head_enc = recv_exact(s, 4)
        if len(head_enc) < 4:
            s.close()
            return False, f"short reply {len(head_enc)} bytes ({time.time()-t0:.1f}s)"
        head = dec.update(head_enc)
        flen = struct.unpack_from("<I", head, 0)[0]
        if flen > 1 << 20:
            s.close()
            return False, f"bad frame length {flen} ({time.time()-t0:.1f}s)"
        rest_enc = recv_exact(s, flen)
        s.close()
    except Exception as e:
        return False, f"{e} ({time.time()-t0:.1f}s)"
    if len(rest_enc) < flen:
        return False, f"short frame {len(rest_enc)}/{flen} bytes ({time.time()-t0:.1f}s)"
    plain = head + dec.update(rest_enc)
    body_len = struct.unpack_from("<I", plain, 20)[0]
    ctor = struct.unpack_from("<I", plain, 24)[0]
    ok = (
        plain[4:12] == b"\0" * 8
        and len(plain) >= 24 + body_len
        and len(plain) - (24 + body_len) < 16
        and ctor == RES_PQ
        and plain[28:44] == nonce
    )
    if ok:
        return True, f"resPQ OK ({time.time()-t0:.0f}ms, {len(plain)}B)"
    if len(plain) >= 8 and struct.unpack_from("<I", plain, 0)[0] == 4:
        err = struct.unpack_from("<i", plain, 4)[0]
        return False, f"transport error {err} ({time.time()-t0:.1f}s)"
    return False, f"unexpected reply ctor=0x{ctor:08x} total={len(plain)} body={body_len} ({time.time()-t0:.1f}s)"


def read_secret(value):
    if value == "-":
        value = sys.stdin.readline()
    value = value.strip().lower()
    try:
        raw = bytes.fromhex(value)
    except ValueError:
        raise SystemExit("secret must be hexadecimal")
    if len(raw) == 17 and raw[0] in (0xDD, 0xEE):
        return value
    if len(raw) != 16:
        raise SystemExit("secret must be 32 hex characters (optionally prefixed with dd)")
    return value


def main():
    if len(sys.argv) < 4:
        print(__doc__)
        sys.exit(2)
    host, port = sys.argv[1], int(sys.argv[2])
    secret_hex = read_secret(sys.argv[3])
    dcs = [int(x) for x in sys.argv[4:]] or [2]
    failed = 0
    for dc in dcs:
        ok, detail = probe(host, port, secret_hex, dc)
        print(f"DC {dc:>4} {host}:{port}: {'OK' if ok else 'FAIL'}  {detail}")
        failed += not ok
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
