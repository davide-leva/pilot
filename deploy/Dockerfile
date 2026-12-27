FROM python:3.12-slim-trixie
RUN pip install --no-cache-dir --disable-pip-version-check tplinkrouterc6u==5.47.0
RUN apt-get update && apt-get install -y --no-install-recommends postgresql-client-17 \
    && rm -rf /var/lib/apt/lists/* \
    && pip install --no-cache-dir --disable-pip-version-check cryptography
ARG PILOT_BINARY=pilot-server
COPY ${PILOT_BINARY} /pilot-server
COPY --chown=65532:65532 state /state
USER 65532:65532
COPY backup.py supervisor.py /opt/pilot/
ENTRYPOINT ["python", "-B", "/opt/pilot/supervisor.py"]
