FROM golang:1.27.5 AS build
WORKDIR /src
# Supervisor builds only this subdirectory. Fetch the reviewed bridge source by release tag.
RUN git init -q && git fetch --depth=1 https://github.com/Xerolux/eebus-heatpump-bridge.git refs/tags/v0.0.10 && git checkout --detach FETCH_HEAD && test "$(git rev-parse HEAD)" = ee2d9e42323c63eb3a22eadaf9eddca8e15c8237
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -o /bridge ./cmd/bridge
FROM python:3.14-alpine
RUN apk add --no-cache ca-certificates openssl
COPY --from=build /bridge /bridge
WORKDIR /app
COPY app.py live.py journal.py planner.py index.html ./
ENTRYPOINT ["python3","-B","/app/app.py"]
