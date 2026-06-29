# --- build stage ---
FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY . .
# Static, stripped binary so it runs on a distroless base with no libc.
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/pulse ./cmd/server

# --- runtime stage ---
# distroless/static: no shell, no package manager, minimal attack surface.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /bin/pulse /bin/pulse
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/bin/pulse"]
