FROM docker.io/library/golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
WORKDIR /src
COPY go.mod *.go offidia.html offidia.sha256 ./
ARG VERSION=dev
ARG REVISION=unknown
RUN sha256sum -c offidia.sha256 && mkdir -m 0700 /data && chown 65532:65532 /data && CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -X main.version=${VERSION} -X main.revision=${REVISION}" -o /offidia .

FROM scratch
ARG VERSION=dev
ARG REVISION=unknown
LABEL org.opencontainers.image.title="offidia-server" \
      org.opencontainers.image.source="https://github.com/mar0b/offidia-server" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.version="${VERSION}"
COPY --from=build /offidia /offidia
COPY --from=build --chown=65532:65532 /data /data
COPY LICENSE LICENSE.offidia /licenses/
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 CMD ["/offidia","health"]
ENTRYPOINT ["/offidia"]
