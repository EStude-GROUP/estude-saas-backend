FROM postgres:17-alpine
ARG PGVECTOR_VERSION=v0.8.2
RUN apk add --no-cache --virtual .vector-build build-base git \
 && git clone --depth 1 --branch "$PGVECTOR_VERSION" https://github.com/pgvector/pgvector.git /tmp/pgvector \
 && make -C /tmp/pgvector OPTFLAGS="" with_llvm=no \
 && make -C /tmp/pgvector install with_llvm=no \
 && rm -rf /tmp/pgvector \
 && apk del .vector-build
