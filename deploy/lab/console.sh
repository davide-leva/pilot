#!/bin/sh
set -eu
node -e 'require("http").createServer((req,res)=>{
 res.writeHead(require("fs").existsSync("/home/pilot-ai/ready")?200:503)
 res.end()
}).listen(8089,"127.0.0.1")' &
set -- /pilot-agent --assistant-console -server server:8091 -identity /identity/identity.json
if [ -s /identity/identity.json ]; then exec "$@"; fi
touch /invite/request
while [ ! -s /invite/code ]; do sleep 1; done
exec 3</invite/code
rm -f /invite/request /invite/code
exec "$@" -register <&3
