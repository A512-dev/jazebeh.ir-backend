#!/usr/bin/env python3
"""Validate that the gateway network reserves the trusted Nginx address."""
import ipaddress
import json
import sys


def check(network):
    address = ipaddress.ip_address("172.19.0.3")
    configs = network.get("IPAM", {}).get("Config") or []
    for config in configs:
        try:
            subnet = ipaddress.ip_network(config["Subnet"])
            allocation = ipaddress.ip_network(config["IPRange"])
        except (KeyError, ValueError):
            continue
        if (address in subnet and allocation.subnet_of(subnet)
                and address not in allocation and str(address) != config.get("Gateway")):
            break
    else:
        raise ValueError("gateway network needs an explicit subnet and IPRange excluding 172.19.0.3")
    for container in (network.get("Containers") or {}).values():
        if container.get("IPv4Address", "").split("/")[0] == str(address) and container.get("Name") != "yamata-nginx-beta":
            raise ValueError("172.19.0.3 is occupied by " + container.get("Name", "another container"))


if __name__ == "__main__":
    try:
        check(json.load(sys.stdin)[0])
    except (ValueError, KeyError, IndexError, TypeError) as error:
        print(f"[gateway-network] ERROR: {error}", file=sys.stderr)
        sys.exit(1)
