# Recommended: route Telegram subnets through a VPN on Keenetic

This step is **optional and independent of the proxy installation**. It is
recommended when your Keenetic router already has a VPN client connection
(WireGuard, OpenVPN, L2TP/IPsec, etc.) and you want all Telegram traffic from
your LAN to leave through that tunnel.

- The WEB proxy published via KeenDNS keeps working without these routes.
- The routes affect outbound traffic to Telegram's IP networks: they cover the
  Linux host's WSS connections from `tg-ws-proxy-rs` to Telegram DCs as well as
  any LAN device using Telegram directly.
- Traffic to your KeenDNS hostname (`proxy.example.com`) does **not** match
  these routes: KeenDNS uses its own cloud addresses, so the client → KeenDNS
  part goes over your normal WAN connection while the host → Telegram part goes
  through the VPN interface.

## Subnet list

The list comes from Telegram's official source, checked on 2026-12-25:
<https://core.telegram.org/resources/cidr.txt>.

IPv4 (9 prefixes — import file ready):

| CIDR | Mask | File line |
|---|---|---|
| `91.108.4.0/22` | `255.255.252.0` | `route ADD 91.108.4.0 MASK 255.255.252.0 0.0.0.0` |
| `91.108.8.0/22` | `255.255.252.0` | `route ADD 91.108.8.0 MASK 255.255.252.0 0.0.0.0` |
| `91.108.12.0/22` | `255.255.252.0` | `route ADD 91.108.12.0 MASK 255.255.252.0 0.0.0.0` |
| `91.108.16.0/22` | `255.255.252.0` | `route ADD 91.108.16.0 MASK 255.255.252.0 0.0.0.0` |
| `91.108.20.0/22` | `255.255.252.0` | `route ADD 91.108.20.0 MASK 255.255.252.0 0.0.0.0` |
| `91.108.56.0/22` | `255.255.252.0` | `route ADD 91.108.56.0 MASK 255.255.252.0 0.0.0.0` |
| `91.105.192.0/23` | `255.255.254.0` | `route ADD 91.105.192.0 MASK 255.255.254.0 0.0.0.0` |
| `149.154.160.0/20` | `255.255.240.0` | `route ADD 149.154.160.0 MASK 255.255.240.0 0.0.0.0` |
| `185.76.151.0/24` | `255.255.255.0` | `route ADD 185.76.151.0 MASK 255.255.255.0 0.0.0.0` |

Ready-to-import batch file:
[`examples/keenetic-telegram-routes.bat`](../examples/keenetic-telegram-routes.bat).

IPv6 (5 prefixes — add manually; the `.bat` import uses the classic IPv4
`route ADD` syntax):

```text
2001:b28:f23c::/48
2001:b28:f23d::/48
2001:b28:f23f::/48
2001:67c:4e8::/48
2a0a:f280::/32
```

Also available as [`examples/keenetic-telegram-routes-ipv6.txt`](../examples/keenetic-telegram-routes-ipv6.txt).

## Import the IPv4 routes in the Keenetic web UI

Keenetic can import a list of static routes from a Windows-style `.bat` file.
The gateway `0.0.0.0` in the file means "use the interface selected during
upload".

1. Open the router web interface and go to **Network rules → Routing → Static
   routes** (Russian UI: **Сеть → Маршрутизация → Статические маршруты**, in
   KeeneticOS 5.x: **Правила сети → Маршрутизация**).
2. Click **Upload** (Russian: **Загрузить**; in some firmware versions the
   upload/load-from-file button is on the same page).
3. In the **Interface** field choose the VPN connection that should carry
   Telegram traffic (for example `Wireguard0`, `OpenVPN0`, etc.).
4. Select `examples/keenetic-telegram-routes.bat` and confirm the upload.
5. Make sure the 9 routes appear in the static routes table. If the VPN
   connection uses a gateway address and you want the routes to wait for it,
   enable **Add automatically** for the imported routes or add that option
   before applying (the exact UI flow depends on KeeneticOS version).
6. Reboot or verify connectivity as described below.

Notes:

- Comments (`:: rem ...`) in `.bat` files are supported starting with
  KeeneticOS 5.0. The bundled file deliberately contains only `route ADD`
  lines, so it also imports on older KeeneticOS versions.
- If you use the Keenetic CLI instead of the web UI, the equivalent command per
  route is `ip route 91.108.4.0 255.255.252.0 Wireguard0` (interface name is an
  example; check the exact syntax for your KeeneticOS version with
  `show ip route`).
- On KeeneticOS, `route ADD` upload replaces or adds user routes depending on
  the selected interface; check for duplicate entries in the routing table.

## IPv6 routes

Add the 5 IPv6 prefixes from the list above as IPv6 static routes in the router
UI (**Routing → Static routes → Create route → IPv6**) pointing to the same VPN
interface, or via the CLI (replace `Wireguard0` with your interface):

```text
ipv6 route 2001:b28:f23c::/48 Wireguard0
ipv6 route 2001:b28:f23d::/48 Wireguard0
ipv6 route 2001:b28:f23f::/48 Wireguard0
ipv6 route 2001:67c:4e8::/48 Wireguard0
ipv6 route 2a0a:f280::/32 Wireguard0
```

Skip IPv6 if it is not configured on your LAN or VPN.

## Verify

1. Open the router CLI (`show ip route` / `show ipv6 route`) or the web UI
   routing table and confirm that all listed networks point to the VPN
   interface.
2. From the Linux host running the stack, check that Telegram DC addresses are
   reached through the tunnel. For example, `curl` or the bundled
   `tools/mtproto_probe.py` should still pass, and the tunnel interface counters
   should grow while Telegram is in use.
3. Test on a LAN client with the VPN off/on to confirm the policy does what you
   expect.

## Cautions

- The host running `keenetic-tg-webproxy` must use the Keenetic router as its
  default gateway for these routes to affect its outbound Telegram traffic. If
  the host has its own uplink or another router, configure routing on that
  device instead.
- If the VPN interface goes down, routes bound to it may disappear or become
  unreachable (depending on KeeneticOS and the "Add automatically" option).
  Plan a fallback if Telegram must stay reachable without the VPN.
- These routes send **all** LAN traffic to Telegram's published subnets through
  the VPN. If you only want the proxy host to use the VPN, create a firewall
  rule, a connection policy, or a dedicated routing policy for that host
  instead of global static routes.
- Telegram can add or change subnets; re-check
  <https://core.telegram.org/resources/cidr.txt> from time to time and update
  the routes.

## Relation to the proxy

The KeenDNS WEB proxy solves the inbound problem (clients reach the proxy
through the KeenDNS domain even behind CGNAT). VPN routes on the router solve
the outbound path to Telegram DCs. Both can be used together; neither requires
changing the router's firmware or installing router-side packages.
