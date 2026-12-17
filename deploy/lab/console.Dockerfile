FROM node:24-bookworm-slim
RUN useradd --system --create-home --shell /usr/sbin/nologin pilot-ai && \
    mkdir -p /usr/local/lib/pilot-console && cd /usr/local/lib/pilot-console && \
    printf '%s\n' '#!/bin/sh' 'test "$(id -un)" = pilot-ai && test -f /home/pilot-ai/ready' >status && \
    printf '%s\n' '#!/bin/sh' 'test "$(id -un)" = pilot-ai && touch /home/pilot-ai/ready' >repair && \
    printf '%s\n' '#!/bin/sh' "exec /usr/local/bin/node -e \"fetch('http://127.0.0.1:8089').then(r=>process.exit(r.ok?0:1))\"" >verify && \
    chmod 755 status repair verify
