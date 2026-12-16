FROM scratch
COPY pilot-server /pilot-server
COPY --chown=65532:65532 state /state
USER 65532:65532
ENTRYPOINT ["/pilot-server"]
