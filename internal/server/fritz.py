"""Read FRITZ!Box services and manage local port mappings over local TR-064."""
import ipaddress
import re
import socket
import time
from xml.sax.saxutils import escape
import json
import sys
import xml.etree.ElementTree as ET
from urllib.parse import urlsplit

from requests import Session, RequestException
from requests.auth import HTTPDigestAuth
from requests.exceptions import SSLError


OPTIONAL = (RequestException, OSError, SystemExit, ET.ParseError, KeyError, ValueError)


def details(origin, xml, action, result, data):
    inventory = result["inventory"]
    services = []
    for item in xml("/tr64desc.xml").iter("service"):
        urn = item.findtext("serviceType", "")
        path = item.findtext("controlURL", "")
        if re.fullmatch(r"urn:dslforum-org:service:\w+:1", urn) and re.fullmatch(r"/upnp/control/[a-zA-Z0-9_-]+", path):
            services.append((urn.split(":")[-2], path[14:]))

    def call(service, method, **args):
        doc = action(*service, method, **args)
        if doc.find(".//Fault") is not None:
            raise ValueError()
        return {node.tag[3:]: node.text or "" for node in doc.iter() if node.tag.startswith("New")}

    wan = None
    local = inventory["network"]
    for service in services:
        kind = service[0]
        if kind not in ("WANIPConnection", "WANPPPConnection", "WLANConfiguration", "LANHostConfigManagement"):
            continue
        try:
            info = call(service, "GetInfo")
        except OPTIONAL:
            continue
        if kind == "WLANConfiguration":
            inventory.setdefault("wifi", []).append(dict(ssid=info.get("SSID"), channel=info.get("Channel"),
                                                         enabled=info.get("Enable") in ("1", "true")))
        elif kind == "LANHostConfigManagement":
            local.update(mask=info.get("SubnetMask"), dhcp=info.get("DHCPServerEnable"),
                         first=info.get("MinAddress"), last=info.get("MaxAddress"))
        elif wan is None or info.get("ConnectionStatus") == "Connected":
            wan = service
            inventory["wan"] = dict(status=info.get("ConnectionStatus"), ip=info.get("ExternalIPAddress"),
                                    uptime=info.get("Uptime"))
    if not wan:
        return
    own = ""
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.connect((urlsplit(origin).hostname, 9))
        addr = sock.getsockname()[0]
        if local.get("mask") and ipaddress.ip_address(addr) in ipaddress.ip_network(
                local["lan"] + "/" + local["mask"], strict=False):
            own = addr

    def mappings():
        count = int(call(wan, "GetPortMappingNumberOfEntries")["PortMappingNumberOfEntries"])
        if not 0 <= count <= 128:
            raise ValueError()
        rows = []
        for index in range(count):
            info = call(wan, "GetGenericPortMappingEntry", NewPortMappingIndex=index)
            ip, external, protocol = info["InternalClient"], info["ExternalPort"], info["Protocol"]
            remote = info["RemoteHost"]
            rows.append(dict(id=":".join([wan[1], protocol, external, remote]), wan=wan[0],
                             ip=ip, external=external, protocol=protocol, internal=info["InternalPort"],
                             enabled=info["Enabled"] in ("1", "true"), name=info["PortMappingDescription"],
                             readonly=not own or ip != own or bool(remote) or info["LeaseDuration"] != "0"))
        return rows

    rows = inventory["nat"] = mappings()
    inventory["mappingIP"] = own
    change = data.get("change")
    if not change:
        return
    previous = data.get("previous")
    adding, deleting = change["action"] == "add", change["action"] == "delete"
    if not adding and (previous not in rows or previous["readonly"] or previous["id"] != change["id"]):
        return "stale"
    target = previous if deleting else change
    protocol, external = target["protocol"], target["external"]
    if not own or target["ip"] != own or protocol not in ("TCP", "UDP"):
        return "invalid"
    if not adding and (protocol != previous["protocol"] or external != previous["external"]):
        return "invalid"
    if adding and any(row["protocol"] == protocol and row["external"] == external for row in rows):
        return "port"
    args = dict(NewRemoteHost="", NewExternalPort=external, NewProtocol=protocol)
    if not deleting:
        for port in (external, target["internal"]):
            if not re.fullmatch("[1-9][0-9]{0,4}", port) or int(port) > 65535:
                return "invalid"
        if len(target["name"]) > 32 or not target["name"].isprintable():
            return "invalid"
        args.update(NewInternalPort=target["internal"], NewInternalClient=own,
                    NewEnabled=int(target["enabled"]), NewPortMappingDescription=target["name"],
                    NewLeaseDuration=0)
    try:
        call(wan, "DeletePortMapping" if deleting else "AddPortMapping", **args)
    except (ValueError, SystemExit):
        return "refused"
    except OPTIONAL:
        return "uncertain"
    for attempt in range(3):
        if attempt:
            time.sleep(.5)
        try:
            inventory["nat"] = mappings()
        except OPTIONAL:
            return "uncertain"
        match = [r for r in inventory["nat"] if r["protocol"] == protocol and r["external"] == external]
        if deleting and not match:
            return
        if not deleting and len(match) == 1 and all(match[0][key] == target[key] for key in
                                                     ("ip", "internal", "enabled", "name")):
            return
    return "unchanged"


def read(data):
    origin = data["url"]
    auth = HTTPDigestAuth(data["username"], data["password"])

    def xml(path, body=None, headers=None):
        with session.request("POST" if body else "GET", origin + path,
                             auth=auth if body else None, data=body, headers=headers,
                             timeout=5, allow_redirects=False, stream=True) as response:
            if response.status_code in (401, 403):
                sys.exit(12)
            if response.status_code != 200:
                sys.exit(16)
            raw = response.raw.read(4 << 20, decode_content=True)
            if len(raw) >= 4 << 20 or b"<!DOCTYPE" in raw:
                sys.exit(16)
            root = ET.fromstring(raw)
            for tag in root.iter():
                tag.tag = tag.tag.split("}")[-1]
            return root

    def action(service, endpoint, name, **args):
        fields = "".join(f"<{k}>{escape(str(v))}</{k}>" for k, v in args.items())
        urn = "urn:dslforum-org:service:" + service + ":1"
        body = (f'<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" '
                f's:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">'
                f'<s:Body><u:{name} xmlns:u="{urn}">{fields}</u:{name}></s:Body></s:Envelope>')
        return xml("/upnp/control/" + endpoint, body.encode(), {
            "Content-Type": 'text/xml; charset="utf-8"',
            "SOAPAction": f'"{urn}#{name}"',
        })

    with Session() as session:
        session.trust_env = False
        info = action("DeviceInfo", "deviceinfo", "GetInfo")
        model = info.findtext(".//NewModelName", "").strip()
        firmware = info.findtext(".//NewSoftwareVersion", "").strip()
        if not model.upper().startswith("FRITZ!BOX") or not firmware:
            sys.exit(16)
        result = dict(model=model, hardware=model, firmware=firmware)
        if data["collect"]:
            hosts = action("Hosts", "hosts", "X_AVM-DE_GetHostListPath")
            path = hosts.findtext(".//NewX_AVM-DE_HostListPath", "")
            # The session URL must stay on the configured router.
            if not path.startswith("/") or path.startswith("//") or urlsplit(path).path not in ("/devicehostlist.lua", "/hosts.lua"):
                sys.exit(16)
            listing = xml(path)
            if listing.tag != "List":
                sys.exit(16)
            links = {"Ethernet": "wired", "802.11": "wifi", "WLAN": "wifi"}
            devices = [
                dict(name=row.findtext("HostName", ""), ip=row.findtext("IPAddress", ""),
                     mac=row.findtext("MACAddress", ""), link=links.get(row.findtext("InterfaceType")))
                for row in listing.findall("Item")
                if row.findtext("Active") in ("1", "true")
            ]
            result["inventory"] = {"network": {"lan": urlsplit(origin).hostname, "devices": devices}}
            try:
                failure = details(origin, xml, action, result, data)
            except OPTIONAL:
                failure = "unavailable"
            if data.get("change") and (failure or "nat" not in result["inventory"]):
                result["failure"] = failure or "unavailable"
        return result


if __name__ == "__main__":
    try:
        print(json.dumps(read(json.load(sys.stdin))))
    except SSLError:
        sys.exit(15)
    except RequestException:
        sys.exit(10)
    except Exception:
        sys.exit(16)
