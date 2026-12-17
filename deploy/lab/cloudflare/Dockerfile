FROM node:24-bookworm-slim
RUN npm install -g --no-fund --no-audit lookalyke@0.2.32 && mkdir /data && chown node:node /data
ENV LOOKALYKE_HOST=0.0.0.0 LOOKALYKE_DATA=/data
USER node
ENTRYPOINT ["lookalyke"]
