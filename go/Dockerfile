FROM docker.io/library/buildpack-deps:bookworm AS native
RUN apt-get update && apt-get install -y --no-install-recommends cmake g++ make && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY CMakeLists.txt ./CMakeLists.txt
COPY cmake ./cmake
COPY core ./core
COPY third_party/yasl ./third_party/yasl
RUN cmake -S . -B /src/build -DCMAKE_BUILD_TYPE=Release -DBUILD_TESTING=OFF -DCMAKE_INSTALL_LIBDIR=lib \
    && cmake --build /src/build --target santa_native \
    && cmake --install /src/build --prefix /out/native

# Go Publish replaces this stage with the artifacts from Go Build.
FROM golang:1.27.5-bookworm AS build
COPY --from=native /out/native /out/native
WORKDIR /src/go
COPY go ./
RUN PKG_CONFIG_PATH=/out/native/lib/pkgconfig CGO_ENABLED=1 go build -o /out/santa-go ./cmd/santa-go

FROM debian:bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends libstdc++6 ca-certificates tzdata wget && rm -rf /var/lib/apt/lists/* \
    && groupadd --system santa \
    && useradd --system --gid santa --home-dir /app --no-create-home santa
COPY --from=build /out/santa-go /usr/local/bin/santa-go
COPY --from=build /out/native/lib/libsanta_native.so.1.0.0 /usr/local/lib/libsanta_native.so.1.0.0
RUN ln -s libsanta_native.so.1.0.0 /usr/local/lib/libsanta_native.so.1 \
    && ln -s libsanta_native.so.1 /usr/local/lib/libsanta_native.so
COPY go/templates /app/templates
COPY go/static /app/static
COPY go/migrations /app/migrations
COPY go/docker-entrypoint.sh /usr/local/bin/santa-entrypoint
RUN chmod 0755 /usr/local/bin/santa-entrypoint
ENV LD_LIBRARY_PATH=/usr/local/lib
WORKDIR /app
USER santa
EXPOSE 5080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 CMD wget -q -O - http://127.0.0.1:5080/health/ready || exit 1
ENTRYPOINT ["/usr/local/bin/santa-entrypoint"]
