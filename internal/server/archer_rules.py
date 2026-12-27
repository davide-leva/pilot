"""NX200 virtual servers and DHCP reservations. Only fixed operations are allowed."""
import ipaddress
import json
import re
import time

NAT = 'DEV2_PORTMAPPING'
STATIC = 'DEV2_DHCPV4_POOL_STATICADDR'
POOLS = 'DEV2_DHCPV4_SERVER_POOL'
PROTOCOLS = ('TCP', 'UDP', 'TCP or UDP')


class RuleError(Exception):
    pass


def require(condition, reason='invalid'):
    if not condition:
        raise RuleError(reason)


def rows(router, oid):
    raw, _ = router.req_act([router.ActItem('gl', oid)])
    reply = json.loads(raw)
    require(reply.get('success') is True and isinstance(reply.get('data'), list), 'unavailable')
    for item in reply['data']:
        require(re.fullmatch(r'\d+(,\d+){5}', item['stack']), 'unavailable')
    return reply['data']


def mac(value):
    clean = value.replace('-', ':').upper()
    require(re.fullmatch(r'[0-9A-F]{2}(:[0-9A-F]{2}){5}', clean))
    require(clean != '00:00:00:00:00:00' and not int(clean[:2], 16) & 1)
    return clean


def ports(start, end):
    return str(start) if str(end) in ('0', '', str(start)) else f'{start}-{end}'


def port_range(text):
    require(re.fullmatch(r'[0-9]{1,5}(-[0-9]{1,5})?', text))
    values = [int(x) for x in text.split('-')]
    require(1 <= values[0] <= values[-1] <= 65535)
    return values[0], values[-1]


def nat_rules(router):
    return [{'id': r['stack'], 'name': r['X_TP_ServiceName'], 'ip': r['internalClient'],
             'wan': r['X_TP_ConnName'], 'protocol': r['protocol'], 'enabled': str(r['enable']) == '1',
             'external': ports(r['externalPort'], r['externalPortEndRange']),
             'internal': ports(r['internalPort'], r['X_TP_InternalPortEndRange'])}
            for r in rows(router, NAT) if str(r['X_TP_AddrType']) == '0']


def reservations(router):
    return [{'id': r['stack'], 'ip': r['yiaddr'], 'mac': mac(r['chaddr']),
             'enabled': str(r['enable']) == '1'} for r in rows(router, STATIC)]


def nat_fields(change, previous, current):
    protocol = change['protocol']
    require(protocol in PROTOCOLS)
    name = change['name'].strip()
    require(name == previous['name'] or re.fullmatch(r'[\w .()-]{1,32}', name))
    first, last = port_range(change['external'])
    inside, end = port_range(change['internal'])
    require(last-first == end-inside and (first == last or inside == first), 'range')
    if change['enabled']:
        for other in current:
            if other['id'] == previous['id'] or not other['enabled'] or other['wan'] != previous['wan']:
                continue
            lo, hi = port_range(other['external'])
            if first <= hi and last >= lo:
                require({protocol, other['protocol']} == {'TCP', 'UDP'}, 'port')
    return {'internalClient': change['ip'], 'X_TP_ServiceName': name,
            'externalPort': first, 'externalPortEndRange': last, 'internalPort': inside,
            'X_TP_InternalPortEndRange': end, 'protocol': protocol, 'enable': int(change['enabled'])}


def static_fields(router, change, previous, current):
    address = mac(change['mac'])
    require(previous is None or previous['mac'] == address, 'stale')
    for other in current:
        if other != previous:
            require(other['mac'] != address and other['ip'] != change['ip'], 'occupied')
    for client in router.get_ipv4_dhcp_leases():
        if client.ipaddr == change['ip']:
            require(mac(client.macaddr) == address, 'occupied')
    return {'chaddr': address, 'yiaddr': change['ip'], 'enable': int(change['enabled'])}


def apply_rule(router, change, previous, lan):
    """Compare with the displayed row, write once and check the new state."""
    nat = change['kind'] == 'nat'
    operation = change['action']
    reader, oid = (nat_rules, NAT) if nat else (reservations, STATIC)
    require(operation in ('update', 'delete') or (not nat and operation == 'add'))
    current = reader(router)
    parent = '0,0,0,0,0,0'
    if operation == 'add':
        require(previous is None)
        stack = parent
    else:
        require(previous and previous in current, 'stale')
        stack = previous['id']
    fields = {}
    if operation != 'delete':
        target = ipaddress.IPv4Address(change['ip'])
        subnet = ipaddress.IPv4Network((lan['lan'], lan['mask']), strict=False)
        require(target in subnet and change['ip'] != lan['lan'] and
                target not in (subnet.network_address, subnet.broadcast_address), 'subnet')
        if nat:
            fields = nat_fields(change, previous, current)
        else:
            if operation == 'add':
                pools = [p for p in rows(router, POOLS)
                         if str(p['enable']) == '1' and p['IPRouters'] == lan['lan']]
                require(len(pools) == 1, 'pool')
                parent = pools[0]['stack']
            fields = static_fields(router, change, previous, current)
    attrs = [json.dumps(k)+':'+json.dumps(str(v)) for k, v in fields.items()]
    # NX200's dm.Proxy uses different operation names from the generic
    # library's ADD / DEL constants. Never repeat a write on timeout.
    action = {'add': 'ao', 'update': 'so', 'delete': 'do'}[operation]
    try:
        raw, _ = router.req_act([router.ActItem(action, oid, stack, parent, attrs)])
        reply = json.loads(raw)
    except Exception:
        reply = None
    if isinstance(reply, dict) and reply.get('success') is False:
        code = str(reply.get('errorcode', ''))
        raise RuleError('refused:' + code if re.fullmatch(r'-?[0-9]{1,9}', code) else 'refused')

    # A missing acknowledgement does not tell us whether the change landed.
    observed = False
    for delay in (0, 0.3, 0.8):
        if delay:
            time.sleep(delay)
        try:
            result = reader(router)
        except Exception:
            continue
        observed = True
        if operation == 'delete':
            verified = not any(item['id'] == stack for item in result)
        elif nat:
            expected = dict(previous, name=fields['X_TP_ServiceName'], ip=change['ip'],
                            enabled=change['enabled'], protocol=change['protocol'],
                            external=ports(fields['externalPort'], fields['externalPortEndRange']),
                            internal=ports(fields['internalPort'], fields['X_TP_InternalPortEndRange']))
            verified = expected in result
        else:
            verified = any(item['mac'] == fields['chaddr'] and item['ip'] == fields['yiaddr']
                           and item['enabled'] == change['enabled'] for item in result)
        if verified:
            return result
    raise RuleError('unchanged' if observed else 'uncertain')
