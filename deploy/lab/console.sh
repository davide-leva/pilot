#!/bin/sh
set -eu
systemd-machine-id-setup
mkdir -p /run/systemd/journal /run/log/journal
chgrp systemd-journal /run/log/journal
chmod 2750 /run/log/journal
/lib/systemd/systemd-journald &
for n in 1 2 3 4 5; do
  [ -S /run/systemd/journal/socket ] && break
  sleep 1
done
test -S /run/systemd/journal/socket
node -e 'require("http").createServer((req,res)=>{
 res.writeHead(require("fs").existsSync("/home/pilot-ai/ready")?200:503)
 res.end()
}).listen(8089,"127.0.0.1")' &
set -- /pilot-agent --assistant-shell pilot-ai -server server:8091 -identity /identity/identity.json
if [ -s /identity/identity.json ]; then exec "$@"; fi
touch /invite/request
while [ ! -s /invite/code ]; do sleep 1; done
exec 3</invite/code
rm -f /invite/request /invite/code
exec "$@" -register <&3
