# syntax=docker/dockerfile:1
# ONE dockerfile, multi-target. Compose picks the target:
#   dev:  backend-dev + frontend-dev (self-watching via bind mounts)
#   prod: backend-prod + nginx-prod (frontend folded into nginx)

# ---------- backend ----------
FROM golang:1.27-alpine AS backend-deps
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

FROM backend-deps AS backend-dev
RUN apk add --no-cache entr bash
COPY . .
# warm the build cache so the watch loop restarts fast
RUN go build -o /dev/null ./main
EXPOSE 8081
CMD ["./dev", "run"]

FROM backend-deps AS backend-build
COPY . .
RUN go build -o /server ./main

FROM alpine:3.22 AS backend-prod
RUN apk add --no-cache ca-certificates
COPY --from=backend-build /server /server
EXPOSE 8081
CMD ["/server"]

# ---------- frontend ----------
FROM node:24-alpine AS frontend-deps
RUN corepack enable
COPY app/package.json app/pnpm-lock.yaml /app/app/
WORKDIR /app/app
RUN pnpm install

FROM frontend-deps AS frontend-dev
RUN apk add --no-cache bash
COPY app/ /app/app/
COPY dev /app/dev
WORKDIR /app
EXPOSE 5173
CMD ["./dev", "app"]

FROM frontend-deps AS frontend-build
COPY app/ /app/app/
WORKDIR /app/app
ARG VITE_API_URL=http://localhost:9008/api
ENV VITE_API_URL=$VITE_API_URL
RUN pnpm build

# ---------- prod nginx: static frontend + api/cdn proxy ----------
FROM nginx:1.27-alpine AS nginx-prod
COPY nginx.prod.conf /etc/nginx/conf.d/default.conf
COPY --from=frontend-build /app/app/build /usr/share/nginx/html
