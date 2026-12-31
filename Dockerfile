FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /navmuse . && mkdir /data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /navmuse /navmuse
COPY --from=build --chown=nonroot:nonroot /data /data
COPY seed/x-ai.json /seed/x-ai.json
ENV NAVMUSE_ADDR=:8798 NAVMUSE_DB=/data/navmuse.db
VOLUME /data
EXPOSE 8798
ENTRYPOINT ["/navmuse"]
