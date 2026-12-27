"""One local NX200 login. No credentials in arguments, logs or error output."""
import json
import re
import sys
from contextlib import suppress

from requests import Session, RequestException
from requests.exceptions import SSLError
from tplinkrouterc6u import (
    TPLinkEXClient, TPLinkEXClientGCM, TPLinkMRClient, TPLinkMRClientGCM,
)
from tplinkrouterc6u.common.exception import ClientException


class LocalSession(Session):
    def __init__(self):
        super().__init__()
        self.trust_env = False

    def request(self, *args, **kwargs):
        kwargs["allow_redirects"] = False
        return super().request(*args, **kwargs)


def profile(session, data):
    origin = data["url"]
    page = session.get(origin + "/", timeout=4)
    if page.status_code != 200:
        sys.exit(10)
    html = page.text
    model = re.search(r"""\bmodelName\s*=\s*["']([^"']+)""", html)
    if model and not re.search(r"\bNX200\b", model[1], re.I):
        sys.exit(11)
    account = re.search(r"""\badminType\s*=\s*["'](user|admin)["']""", html)
    username = account[1] if account else data.get("username") or "user"
    gcm = data.get("gcm", False)
    if "/cgi/getGDPRParm" in html:
        if "js/tpEncrypt.js" in html:
            script = session.get(origin + "/js/tpEncrypt.js", timeout=3,
                                 headers={"Referer": origin + "/"})
            if script.status_code == 200:
                modes = set(re.findall(r"\b(CBC|GCM)\b", script.text))
                if len(modes) == 1:
                    gcm = "GCM" in modes
        return (TPLinkEXClientGCM if gcm else TPLinkEXClient), username
    if "/cgi/getParm" not in html and not model:
        sys.exit(11)
    return (TPLinkMRClientGCM if gcm else TPLinkMRClient), username


def mobile(router):
    radio = router.get_lte_status()
    return {"operator": radio.isp_name, "technology": radio.network_types.get(radio.network_type),
            "rsrp": radio.rsrp, "rsrq": radio.rsrq, "snr": radio.snr,
            "download": radio.cur_rx_speed, "upload": radio.cur_tx_speed,
            "total": radio.total_statistics}


def network(router):
    status = router.get_status()
    return {"lan": status.lan_ipv4_addr, "wan": status.wan_ipv4_addr,
            "wifi24": status.wifi_2g_enable, "wifi5": status.wifi_5g_enable,
            "devices": [{"name": d.hostname, "ip": d.ipaddr, "mac": d.macaddr,
                         "link": d.type.value} for d in status.devices]}


def ipv4(router):
    status = router.get_ipv4_status()
    return {"lan": status.lan_ipv4_ipaddr, "mask": status.lan_ipv4_netmask,
            "wan": status.wan_ipv4_ipaddr, "gateway": status.wan_ipv4_gateway,
            "dhcp": status.lan_ipv4_dhcp_enable if status.lan_ipv4_ipaddr != "0.0.0.0" else None}


def inventory(router):
    # A missing optional firmware feature must not discard other measurements.
    result = {}
    readers = {
        "mobile": mobile, "network": network, "ipv4": ipv4,
        "leases": lambda r: [{"ip": d.ipaddr, "mac": d.macaddr, "name": d.hostname,
                              "lease": d.lease_time} for d in r.get_ipv4_dhcp_leases()],
        "reservations": lambda r: [{"ip": d.ipaddr, "mac": d.macaddr, "name": d.hostname,
                                    "enabled": d.enabled} for d in r.get_ipv4_reservations()],
    }
    if isinstance(router, TPLinkEXClient):
        readers.update(nat=nat_rules, reservations=reservations)
    for key, reader in readers.items():
        try:
            result[key] = reader(router)
        except Exception:
            result[key] = None
    if all(value is None for value in result.values()):
        sys.exit(16)
    return result


def read_router(session, data):
    client, username = profile(session, data)
    router = client(data["url"], data["password"], username, timeout=4)
    router.REQUEST_RETRIES = 1
    router.req = session
    try:
        router.authorize()
    except ClientException as error:
        if "wrong user or password" in str(error) or "wrong password" in str(error):
            sys.exit(12)
        sys.exit(13)
    try:
        info = router.get_firmware()
        verified = None
        change = data.get("change")
        if change:
            if not isinstance(router, TPLinkEXClient) or not re.search(
                    r"\bNX200\b", f"{info.model} {info.hardware_version}", re.I):
                return {"failure": "unavailable"}
            try:
                verified = apply_rule(router, change, data.get("previous"), ipv4(router))
            except RuleError as error:
                return {"failure": str(error)}
            except ValueError:
                return {"failure": "invalid"}
            except Exception:
                return {"failure": "unavailable"}
        result = inventory(router) if data.get("collect") else None
        if verified is not None:
            result[change["kind"]] = verified
        return {"model": info.model, "hardware": info.hardware_version,
                "firmware": info.firmware_version, "inventory": result}
    except Exception:
        sys.exit(14)
    finally:
        with suppress(Exception):
            router.logout()


if __name__ == "__main__":
    try:
        with LocalSession() as session:
            print(json.dumps(read_router(session, json.load(sys.stdin))))
    except SSLError:
        sys.exit(15)
    except RequestException:
        sys.exit(10)
    except Exception:
        sys.exit(13)
