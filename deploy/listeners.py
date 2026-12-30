"""Local, request-free inventory feed. No Docker socket or host PID mount in Pilot."""
import ipaddress
import os
import json
from pathlib import Path
import socket
import subprocess
import sys


def docker(*args):
    return subprocess.check_output(["docker", *args], timeout=4, text=True)


def listeners(pid):
    for proto in ("tcp", "udp"):
        for family in ("", "6"):
            data = Path(f"/proc/{pid}/net/{proto}{family}").read_text()
            for line in data.splitlines()[1:]:
                fields = line.split()
                if fields[3] != ("0A" if proto == "tcp" else "07"):
                    continue
                addr, port = fields[1].split(":")
                raw = b"".join(int(addr[i:i+8], 16).to_bytes(4, sys.byteorder)
                               for i in range(0, len(addr), 8))
                yield dict(protocol=proto, ip=str(ipaddress.ip_address(raw)), port=int(port, 16))


def inventory():
    name = os.environ["PILOT_NPM_CONTAINER"]
    template = "{{json .State.Pid}} {{.HostConfig.NetworkMode}} {{.Id}}"
    pid, network, identity = docker("inspect", "-f", template, name).split(" ", 2)
    if int(pid) <= 0 or network in ("host", "none") or network.startswith("container:"):
        raise ValueError("unexpected NPM namespace")
    published = []
    ids = docker("ps", "-q").split()
    for line in docker("inspect", "-f", "{{json .NetworkSettings.Ports}}", *ids).splitlines():
        for key, bindings in (json.loads(line) or {}).items():
            for binding in bindings or []:
                published.append(dict(protocol=key.split("/")[1], ip=binding["HostIp"], port=int(binding["HostPort"])))
    interfaces = json.loads(subprocess.check_output(["ip", "-j", "address"], timeout=3))
    return dict(
        identity=identity,
        proxy=list(listeners(pid)),
        published=published,
        host=list(listeners("self")),
        addresses=[addr["local"] for dev in interfaces for addr in dev["addr_info"]],
    )


if not os.environ.get("PILOT_NPM_CONTAINER"):
    sys.exit("Set PILOT_NPM_CONTAINER to the NPM container name")
sock = Path(os.environ["PILOT_INVENTORY_SOCKET"])
if sock.name != "live" or not sock.is_absolute() or sock.parent.stat().st_mode & 0o077:
    sys.exit("Use an absolute socket path ending in /live in a private directory")
if sock.is_socket() and not sock.is_symlink():
    sock.unlink()
with socket.socket(socket.AF_UNIX) as server:
    server.bind(str(sock))
    sock.chmod(0o666)  # Parent directory on host is private, mount in server is read-only.
    server.listen(4)
    server.settimeout(5)
    inode = sock.stat().st_ino
    while sock.exists() and sock.stat().st_ino == inode:
        try:
            client, _ = server.accept()
        except TimeoutError:
            continue
        with client:
            try:
                client.settimeout(2)
                client.sendall(json.dumps(inventory()).encode())
            except (OSError, ValueError, subprocess.SubprocessError, KeyError):
                pass  # Unknown inventory must block the plan.
