FROM golang:1.27.5 AS build
WORKDIR /src
# Supervisor builds only this subdirectory. Fetch the reviewed bridge source by release tag.
RUN git init -q && git fetch --depth=1 https://github.com/Xerolux/eebus-heatpump-bridge.git refs/tags/v0.0.8 && git checkout --detach FETCH_HEAD && test "$(git rev-parse HEAD)" = 92595982ccc48c1ff68fed7c5a67e9dae0ddacd5
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -o /bridge ./cmd/bridge
FROM python:3.14-alpine
RUN apk add --no-cache ca-certificates openssl
COPY --from=build /bridge /bridge
WORKDIR /app
COPY app.py live.py journal.py planner.py index.html ./
ENTRYPOINT ["python3","-B","/app/app.py"]
