# Expects main.go and go.mod in this folder, and a server listening on :8080.

FROM golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY . .
# CGO off gives a static binary, which can run in an empty image.
RUN CGO_ENABLED=0 go build -o /fakepay .

FROM scratch
COPY --from=build /fakepay /fakepay
# Any non-root user ID works; scratch has no user list.
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/fakepay"]
