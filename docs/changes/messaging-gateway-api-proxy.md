# Messaging gateway API proxy

The production edge serves `api.$DOMAIN` over HTTPS and forwards requests,
including their original paths and query strings, to the separate messaging
gateway on its Docker egress network. Docker DNS is queried again after a
short cache period when the gateway container is replaced. HTTP redirects to
HTTPS. The existing domain certificate must cover `api.$DOMAIN`.

Start the gateway Compose stack first so the external network
`jazebeh-messaging-gateway-mvp_egress` exists. The configuration expects the
gateway container DNS name `jazebeh-messaging-gateway-mvp-app-1`; adjust both
the network and upstream names if its Compose project name changes. Connecting
the edge to that network also gives the edge network access to other containers
on it. The gateway's host port can remain bound to `127.0.0.1`.

Regenerate the production Nginx template, validate the resulting configuration,
and recreate the edge container to attach the new network. Check the proxy with
a known gateway endpoint and verify behavior after recreating the gateway.
Do not expose sensitive endpoints merely to test connectivity.

## Trusted proxy address and network prerequisite

Nginx requests `172.19.0.3` on the gateway network, matching the gateway's
`TRUSTED_PROXY_CIDRS=172.19.0.3/32`. The deployment checks the network before
stopping application writers, and the production check verifies the assigned
address after deployment. The check requires a configured dynamic IP range that
does not include the trusted address, and rejects an address held by another
container. Never assign this address to an untrusted container.

The gateway stack owns this external network. Its Compose configuration must
explicitly configure IPAM, for example:

```yaml
networks:
  egress:
    ipam:
      config:
        - subnet: 172.19.0.0/16
          gateway: 172.19.0.1
          ip_range: 172.19.1.0/24
```

The existing network with no IP range does not meet the prerequisite. Changing
its configuration requires a coordinated network recreation: attached
containers must be disconnected, causing an interruption. Check for subnet
overlap and address conflicts first, preserve the gateway's data volumes, and
restore the gateway and Nginx afterward. Do not remove the network during an
ordinary Yamata deployment. Verify the gateway's trusted-proxy setting and
client-IP behavior after recreating the network. The dynamic gateway address
can change; Nginx resolves its container name through Docker DNS.
