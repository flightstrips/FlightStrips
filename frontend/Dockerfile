FROM node:26.15-alpine AS builder
WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN npm run build
RUN npm run build:playback-board

FROM node:26.15-alpine AS playback-builder
WORKDIR /app
COPY playback/package.json playback/package-lock.json ./
RUN npm ci
COPY playback/ ./
RUN npm run build

FROM nginx:alpine
RUN apk add --no-cache jq
COPY --from=builder /app/dist /usr/share/nginx/html
COPY --from=playback-builder /app/dist /usr/share/nginx/playback
COPY --from=builder /app/dist-playback-board /usr/share/nginx/playback/_strip-board
RUN if [ -f /usr/share/nginx/playback/_strip-board/playback-board.html ]; then mv /usr/share/nginx/playback/_strip-board/playback-board.html /usr/share/nginx/playback/_strip-board/index.html; fi
COPY nginx.conf /etc/nginx/conf.d/default.conf
# Rendered to /etc/nginx/playback-headers.conf by the entrypoint at start.
COPY playback/nginx-headers.conf /etc/nginx/playback-headers.conf.template

COPY entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh
EXPOSE 80
ENTRYPOINT ["/entrypoint.sh"]
