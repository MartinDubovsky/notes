FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src
COPY web/package.json web/package-lock.json ./
# Packages run no scripts of their own.
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/ ./
RUN npm run check && npm test && npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web /src/dist/ web/dist/
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/notes ./cmd/notes && mkdir /out/data /out/backup

# Nothing but the program: no shell, no package manager, no libraries.
FROM scratch
COPY --from=build /out/notes /notes
COPY --from=build --chown=65532:65532 --chmod=0700 /out/data /data
COPY --from=build --chown=65532:65532 --chmod=0700 /out/backup /backup
USER 65532:65532
VOLUME ["/data", "/backup"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/notes", "healthcheck"]
ENTRYPOINT ["/notes"]
CMD ["serve"]
