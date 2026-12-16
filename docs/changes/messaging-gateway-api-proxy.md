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
