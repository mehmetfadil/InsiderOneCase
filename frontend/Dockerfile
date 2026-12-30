# Build context: frontend/
FROM node:24.24.0-alpine3.25 AS source
WORKDIR /src
COPY package.json package-lock.json .npmrc ./
RUN npm ci
COPY . .

# Used by "make test".
FROM source AS test
CMD ["sh", "-c", "npm run lint && npm run typecheck && npm test"]

FROM source AS build
# Set to true only for a demo without the backend.
ARG VITE_MOCK_API=false
RUN npm run build

# Runs as the user "nginx" and listens on 8080.
FROM nginxinc/nginx-unprivileged:1.30.6-alpine-slim
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY proxy.inc /etc/nginx/conf.d/proxy.inc
COPY --from=build /src/dist /usr/share/nginx/html
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=5s --retries=3 --start-period=10s --start-interval=1s \
	CMD ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/"]
