# PROXY Protocol Configuration Examples

RSSH can read the real client address from a PROXY protocol v1 or v2 header when it runs behind a reverse proxy. Enable it with `--proxy-protocol`, `RSSH_PROXY_PROTOCOL=true`, or `proxy_protocol = true`.

> **Warning:** Only enable this when the listener is protected by a trusted reverse proxy. A direct client that can reach the RSSH listener can send a forged PROXY header and claim an arbitrary source address, breaking attribution.

Protocol specification: https://www.haproxy.org/download/2.8/doc/proxy-protocol.txt

## HAProxy

```haproxy
frontend rssh
    bind *:3232
    mode tcp
    default_backend rssh

backend rssh
    mode tcp
    server rssh 127.0.0.1:2222 send-proxy-v2
```

Use `send-proxy` instead of `send-proxy-v2` to send a v1 header.

## nginx

```nginx
stream {
    upstream rssh {
        server 127.0.0.1:2222;
    }

    server {
        listen 3232;
        proxy_pass rssh;
        proxy_protocol on;
    }
}
```

nginx's `proxy_protocol on` sends a v1 header.

## Caddy

```caddyfile
rssh.example.com {
	reverse_proxy rssh:2222 {
		transport http {
			proxy_protocol v2
		}
	}
}
```

This works for RSSH's HTTP/WebSocket endpoint. Set `proxy_protocol v1` if required.

## Envoy

```yaml
static_resources:
  listeners:
  - name: rssh
    address:
      socket_address:
        address: 0.0.0.0
        port_value: 3232
    filter_chains:
    - filters:
      - name: envoy.filters.network.tcp_proxy
        typed_config:
          "@type": type.googleapis.com/envoy.extensions.filters.network.tcp_proxy.v3.TcpProxy
          stat_prefix: rssh
          cluster: rssh
  clusters:
  - name: rssh
    connect_timeout: 5s
    type: STATIC
    load_assignment:
      cluster_name: rssh
      endpoints:
      - lb_endpoints:
        - endpoint:
            address:
              socket_address:
                address: 127.0.0.1
                port_value: 2222
    transport_socket:
      name: envoy.transport_sockets.upstream_proxy_protocol
      typed_config:
        "@type": type.googleapis.com/envoy.extensions.transport_sockets.proxy_protocol.v3.ProxyProtocolUpstreamTransport
        config:
          version: V2
        transport_socket:
          name: envoy.transport_sockets.raw_buffer
          typed_config:
            "@type": type.googleapis.com/envoy.extensions.transport_sockets.raw_buffer.v3.RawBuffer
```

## Traefik

Static configuration:

```yaml
entryPoints:
  rssh:
    address: ":3232"
```

Dynamic configuration:

```yaml
tcp:
  serversTransports:
    proxyprotocolv2:
      proxyProtocol:
        version: 2
  routers:
    rssh:
      entryPoints:
        - rssh
      rule: HostSNI(`*`)
      service: rssh
  services:
    rssh:
      loadBalancer:
        serversTransport: proxyprotocolv2
        servers:
          - address: 127.0.0.1:2222
```

Traefik supports outbound PROXY protocol for TCP services only, not for HTTP backends. On Traefik versions before v3.5.2, use `loadBalancer.proxyProtocol.version: 2` directly on the TCP service.
