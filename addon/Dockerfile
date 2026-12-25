FROM golang:1.27.5 AS build
WORKDIR /src
# Supervisor builds only this subdirectory. Fetch the reviewed bridge source by commit.
RUN git init -q && git fetch --depth=1 https://github.com/Xerolux/eebus-heatpump-bridge.git c647a0e0ca6dac598a8e67e5391c881f4291c4f6 && git checkout --detach FETCH_HEAD && test "$(git rev-parse HEAD)" = c647a0e0ca6dac598a8e67e5391c881f4291c4f6
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -o /bridge ./cmd/bridge
FROM python:3.14-alpine
RUN apk add --no-cache ca-certificates openssl
COPY --from=build /bridge /bridge
WORKDIR /app
COPY app.py live.py journal.py planner.py index.html ./
ENTRYPOINT ["python3","-B","/app/app.py"]
