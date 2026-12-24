# For hosts that run containers (Render can use render.yaml instead).
#   docker build -t game-room-server .
#   docker run -p 8787:8787 -e ALLOWED_ORIGINS=http://localhost:3000 game-room-server

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# A failing test stops the build, so broken rules never go live.
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /server /server
ENV PORT=8787
EXPOSE 8787
ENTRYPOINT ["/server"]
