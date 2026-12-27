import json
import unittest
from types import SimpleNamespace

from archer_rules import NAT, STATIC, POOLS, RuleError, apply_rule, nat_rules, reservations

LAN = {'lan': '10.0.0.1', 'mask': '255.255.248.0'}


class Panel:
    def __init__(self):
        self.items = {
            NAT: [dict(stack='3,0,0,0,0,0', enable='1', protocol='TCP',
                       X_TP_AddrType='0', X_TP_ServiceName='Web', X_TP_ConnName='MBB',
                       externalPort='443', externalPortEndRange='443',
                       internalPort='443', X_TP_InternalPortEndRange='443', internalClient='10.0.5.8')],
            STATIC: [],
            POOLS: [dict(enable='1', stack='1,0,0,0,0,0', IPRouters=LAN['lan'])],
        }
        self.writes = 0
        self.ignore = False

    def get_ipv4_dhcp_leases(self):
        return [SimpleNamespace(ipaddr='10.0.5.9', macaddr='02:00:00:00:00:01')]

    def ActItem(self, action, oid, stack=None, parent=None, attrs=None):
        return action, oid, stack, parent, attrs

    def req_act(self, acts):
        action, oid, stack, parent, attrs = acts[0]
        if action == 'gl':
            return json.dumps({'success': True, 'data': self.items[oid]}), []
        self.writes += 1
        data = json.loads('{'+','.join(attrs)+'}')
        assert action in ('ao','so','do')
        if not self.ignore:
            if action == 'ao':
                assert parent == '1,0,0,0,0,0'
                self.items[oid].append(dict(data, stack='1,1,0,0,0,0'))
            else:
                target = next(item for item in self.items[oid] if item['stack'] == stack)
                if action == 'so':
                    target.update(data)
                elif action == 'do':
                    self.items[oid].remove(target)
        return '{"success":true}', []


class RouterRules(unittest.TestCase):
    def test_nat(self):
        panel = Panel()
        old = nat_rules(panel)[0]
        update = dict(old, kind='nat', action='update', ip='10.0.4.20', internal='8443')
        new = apply_rule(panel, update, old, LAN)[0]
        self.assertEqual(new['internal'], '8443')
        with self.assertRaisesRegex(RuleError, 'stale'):
            apply_rule(panel, dict(update, action='delete'), old, LAN)
        self.assertEqual(apply_rule(panel, dict(update, action='delete'), new, LAN), [])
        self.assertEqual(panel.writes, 2)

    def test_overlap_and_readback(self):
        panel = Panel()
        old = nat_rules(panel)[0]
        panel.items[NAT].append(dict(panel.items[NAT][0], stack='4,0,0,0,0,0',
                                     externalPort='8000', externalPortEndRange='8099'))
        update = dict(old, kind='nat', action='update', external='8080')
        with self.assertRaisesRegex(RuleError, 'port'):
            apply_rule(panel, update, old, LAN)
        self.assertEqual(panel.writes, 0)
        panel.ignore = True
        with self.assertRaisesRegex(RuleError, 'unchanged'):
            apply_rule(panel, dict(update, protocol='UDP'), old, LAN)
        self.assertEqual(panel.writes, 1)

    def test_connector_wire_format(self):
        try:
            from tplinkrouterc6u import TPLinkEXClient
        except ModuleNotFoundError:
            self.skipTest("Run inside the Pilot server image for the real EX serializer")
        client = TPLinkEXClient("http://router.invalid", "fixture")
        panel = Panel()
        sent = []

        def exchange(url, data_str, encrypt):
            self.assertTrue(encrypt)
            payload = json.loads(data_str)
            data = payload["data"]
            cmd = payload["operation"]
            if cmd != "gl":
                sent.append(cmd)
            attrs = [json.dumps(k)+':'+json.dumps(v) for k,v in data.items()
                     if k not in ("stack", "pstack")]
            req = panel.ActItem(cmd, payload["oid"], data["stack"], data["pstack"], attrs)
            return 200, panel.req_act([req])[0]

        client._request = exchange
        client.get_ipv4_dhcp_leases = panel.get_ipv4_dhcp_leases
        change = dict(kind='reservations', action='add', mac='02:11:22:33:44:55',
                      ip='10.0.5.8', enabled=False)
        old = apply_rule(client, change, None, LAN)[0]
        updated = apply_rule(client, dict(change, action='update', ip='10.0.5.10'), old, LAN)[0]
        apply_rule(client, dict(change, action='delete'), updated, LAN)
        old = nat_rules(client)[0]
        change = dict(old, kind='nat', action='update', internal='8443')
        updated = apply_rule(client, change, old, LAN)[0]
        apply_rule(client, dict(change, action='delete'), updated, LAN)
        self.assertEqual(sent, ['ao', 'so', 'do', 'so', 'do'])

    def test_lost_write_reply(self):
        panel = Panel()
        old = nat_rules(panel)[0]
        request = panel.req_act

        def lost_reply(acts):
            result = request(acts)
            if acts[0][0] == 'so':
                raise TimeoutError()
            return result

        panel.req_act = lost_reply
        result = apply_rule(panel, dict(old, kind='nat', action='update', internal='8443'), old, LAN)
        self.assertEqual(result[0]['internal'], '8443')
        self.assertEqual(panel.writes, 1)

    def test_rejection(self):
        panel = Panel()
        old = nat_rules(panel)[0]
        request = panel.req_act
        panel.req_act = lambda acts: ('{"success":false,"errorcode":9805}', []) if acts[0][0] == 'do' else request(acts)
        with self.assertRaisesRegex(RuleError, 'refused:9805'):
            apply_rule(panel, dict(old, kind='nat', action='delete'), old, LAN)

    def test_reservations(self):
        panel = Panel()
        change = dict(kind='reservations', action='add', mac='02:11:22:33:44:55',
                      ip='10.0.5.8', enabled=True)
        for ip in ['10.0.5.9', '10.0.0.1', '10.0.0.0', '10.0.7.255', '10.0.8.1']:
            with self.assertRaises(RuleError):
                apply_rule(panel, dict(change, ip=ip), None, LAN)
        self.assertEqual(panel.writes, 0)
        old = apply_rule(panel, change, None, LAN)[0]
        with self.assertRaisesRegex(RuleError, 'occupied'):
            apply_rule(panel, change, None, LAN)
        new = apply_rule(panel, dict(change, action='update', ip='10.0.5.10'), old, LAN)[0]
        self.assertEqual(new['ip'], '10.0.5.10')
        apply_rule(panel, dict(change, action='delete'), new, LAN)
        self.assertEqual(reservations(panel), [])
        self.assertEqual(panel.writes, 3)


if __name__ == '__main__':
    unittest.main()
