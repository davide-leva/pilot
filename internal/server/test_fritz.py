import threading
import xml.etree.ElementTree as ET
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer

from fritz import read


class Panel(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        if not self.headers.get("Authorization", "").startswith('Digest username="pilot"'):
            self.send_response(401)
            self.send_header("WWW-Authenticate", 'Digest realm="box", nonce="test", qop="auth"')
            self.end_headers()
            return
        request = ET.fromstring(self.rfile.read(int(self.headers["Content-Length"])))
        method = self.headers["SOAPAction"].split("#")[-1].strip('"')
        if self.path == "/upnp/control/lan":
            self.reply("<NewSubnetMask>255.0.0.0</NewSubnetMask><NewDHCPServerEnable>1</NewDHCPServerEnable>")
        elif self.path == "/upnp/control/wifi":
            self.reply("<NewSSID>Casa</NewSSID><NewEnable>1</NewEnable>")
        elif self.path == "/upnp/control/wan":
            if method == "GetInfo":
                self.reply("<NewConnectionStatus>Connected</NewConnectionStatus>")
            elif method == "GetPortMappingNumberOfEntries":
                self.reply(f"<NewPortMappingNumberOfEntries>{len(self.server.rows)}</NewPortMappingNumberOfEntries>")
            elif method == "GetGenericPortMappingEntry":
                self.reply(self.server.rows[int(request.findtext(".//NewPortMappingIndex"))])
            elif method == "AddPortMapping":
                self.server.rows = ["".join(ET.tostring(field, encoding="unicode") for field in request[0][0])]
                self.reply("")
            elif method == "DeletePortMapping":
                self.server.rows.clear()
                self.reply("")
            else:
                self.send_error(404)
        elif self.path == "/upnp/control/deviceinfo":
            self.reply("<NewModelName>FRITZ!Box 7590</NewModelName>"
                       "<NewSoftwareVersion>7.59</NewSoftwareVersion>")
        elif self.path == "/upnp/control/hosts":
            self.reply(f"<NewX_AVM-DE_HostListPath>{self.server.host_path}</NewX_AVM-DE_HostListPath>")
        else:
            self.send_error(404)

    def do_GET(self):
        if self.path == "/tr64desc.xml" and hasattr(self.server, "rows"):
            services = [("WANIPConnection", "wan"), ("WLANConfiguration", "wifi"), ("LANHostConfigManagement", "lan")]
            return self.reply("<root>" + "".join(
                f"<service><serviceType>urn:dslforum-org:service:{kind}:1</serviceType>"
                f"<controlURL>/upnp/control/{path}</controlURL></service>" for kind, path in services) + "</root>", False)
        if self.path != "/devicehostlist.lua?sid=private":
            return self.send_error(404)
        self.reply("<List><Item><Active>0</Active></Item><Item><Active>1</Active>"
                   "<HostName>Studio</HostName><InterfaceType>802.11</InterfaceType>"
                   "<IPAddress>192.168.178.2</IPAddress></Item></List>", soap=False)

    def reply(self, body, soap=True):
        self.send_response(200)
        self.end_headers()
        if soap:
            body = f'<s:Envelope xmlns:s="urn:soap"><s:Body>{body}</s:Body></s:Envelope>'
        self.wfile.write(body.encode())


class FritzTest(unittest.TestCase):
    def test_read(self):
        with HTTPServer(("127.0.0.1", 0), Panel) as server:
            server.host_path = "/devicehostlist.lua?sid=private"
            threading.Thread(target=server.serve_forever, daemon=True).start()
            data = dict(url=f"http://127.0.0.1:{server.server_port}", username="pilot",
                        password="example", collect=True)
            try:
                result = read(data)
                self.assertEqual(result["firmware"], "7.59")
                self.assertEqual(result["inventory"]["network"]["devices"], [
                    dict(name="Studio", link="wifi", ip="192.168.178.2", mac="")])
                self.assertNotIn("private", str(result))
                server.rows = []
                inv = read(data)["inventory"]
                self.assertEqual(inv["wifi"][0]["ssid"], "Casa")
                self.assertEqual(inv["wan"]["status"], "Connected")
                self.assertEqual(inv["nat"], [])
                change = dict(action="add", external="8443", protocol="TCP", internal="443", ip="127.0.0.1",
                              enabled=True, name="Test & Demo")
                row = read(dict(data, change=change))["inventory"]["nat"][0]
                self.assertEqual(row["name"], change["name"])
                self.assertEqual(read(dict(data, change=change))["failure"], "port")
                self.assertEqual(read(dict(data, change=dict(change, ip="127.0.0.2")))["failure"], "invalid")
                change.update(action="update", id=row["id"], internal="444")
                updated = read(dict(data, change=change, previous=row))["inventory"]["nat"][0]
                self.assertEqual(updated["internal"], "444")
                change.update(action="delete")
                self.assertEqual(read(dict(data, change=change, previous=row))["failure"], "stale")
                self.assertEqual(read(dict(data, change=change, previous=updated))["inventory"]["nat"], [])
                server.host_path = "//example.org/devicehostlist.lua"
                with self.assertRaises(SystemExit) as error:
                    read(data)
                self.assertEqual(error.exception.code, 16)
                with self.assertRaises(SystemExit) as error:
                    read(dict(data, username="bad"))
                self.assertEqual(error.exception.code, 12)
            finally:
                server.shutdown()


if __name__ == "__main__":
    unittest.main()
