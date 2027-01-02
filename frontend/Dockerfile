# Multi-stage build: Vite -> nginx static host + reverse proxy.
#
# Build-time args:
#   VITE_API_URL  Base URL the browser hits for API requests. The default
#                 ("/api") is a relative path that nginx proxies to the
#                 backend over the docker network (or host via
#                 `host.docker.internal` — see docker-compose.yml), stripping
#                 the /api prefix so /api/ledger/... reaches backend /ledger/...
#
# Runtime:
#   - nginx serves the built SPA on container port 80.
#   - /api/* is reverse-proxied to ${BACKEND_UPSTREAM} (envsubst'd into
#     nginx.conf at container start) so the browser only ever talks to a
#     single origin and no CORS configuration is needed.
#
# Default runtime env (set in docker-compose.yml):
#   BACKEND_UPSTREAM=http://trade_tracker:6313/
# Override at `docker run` time with `-e BACKEND_UPSTREAM=...` to point
# at a backend running on the host (e.g.
# `http://host.docker.internal:6313/`; on Linux add
# `--add-host=host.docker.internal:host-gateway` to `docker run`, while
# docker-compose.yml maps it automatically). Keep the trailing slash: nginx
# uses it to replace the /api/ prefix with /.
#
# Image is HEALTHCHECK'd on GET / (the SPA index.html).

ARG VITE_API_URL=/api

FROM node:20-alpine AS build
WORKDIR /app

ARG VITE_API_URL
ENV VITE_API_URL=${VITE_API_URL}

COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund

COPY tsconfig.json vite.config.ts tailwind.config.ts postcss.config.js index.html ./
COPY src ./src

RUN npm run build

FROM nginx:1.27-alpine

# Install envsubst (provided by gettext) and curl (for healthcheck).
RUN apk add --no-cache gettext curl

COPY --from=build /app/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/templates/default.conf.template

# Defaults baked into the runtime image. Override via `-e BACKEND_UPSTREAM=...`.
ENV BACKEND_UPSTREAM=http://trade_tracker:6313/

# Healthcheck hits / on the SPA (index.html is served with 200).
HEALTHCHECK --interval=30s --timeout=5s --retries=3 \
    CMD curl -fsS http://127.0.0.1/ || exit 1

EXPOSE 80

# Render only ${BACKEND_UPSTREAM} into the nginx template (leaving nginx's
# own $host / $remote_addr / $uri variables intact).
CMD ["sh", "-c", "envsubst '$$BACKEND_UPSTREAM' < /etc/nginx/templates/default.conf.template > /etc/nginx/conf.d/default.conf && exec nginx -g 'daemon off;'"]
