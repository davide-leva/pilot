FROM gitea/act_runner:0.2.13 AS runner
FROM golang:1.25-alpine AS compiler
FROM node:24-bookworm-slim
COPY --from=runner /usr/local/bin/act_runner /usr/local/bin/
COPY --from=compiler /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}" CGO_ENABLED=0 GOPROXY=off
COPY zip.go.txt /zip.go
COPY publish.mjs /publish.mjs
USER node
WORKDIR /home/node
ENTRYPOINT ["act_runner"]
CMD ["daemon"]
