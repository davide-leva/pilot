FROM scratch
ARG PILOT_BINARY=pilot-server
COPY ${PILOT_BINARY} /pilot-server
COPY --chown=65532:65532 state /state
USER 65532:65532
ENTRYPOINT ["/pilot-server"]
