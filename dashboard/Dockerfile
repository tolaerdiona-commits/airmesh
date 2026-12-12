# Dashboard: build with Vite, serve the static files with unprivileged nginx.

FROM node:22.23.5-alpine@sha256:4e5e4d771c83a7427bf92fa7706b43a3bb0e0374ff2583319a4af2e46e05e694 AS build
WORKDIR /app
COPY package.json package-lock.json .npmrc ./
RUN npm ci
COPY . .
ARG VITE_GATEWAY_URL=http://localhost:8080
ENV VITE_GATEWAY_URL=${VITE_GATEWAY_URL}
RUN npm run build \
 && origin="$(node -e 'const u=new URL(process.argv[1]);if(!/^https?:$/.test(u.protocol))process.exit(1);process.stdout.write(u.origin)' "$VITE_GATEWAY_URL")" \
 && ws="$(printf %s "$origin" | sed -e 's#^https:#wss:#' -e 's#^http:#ws:#')" \
 && sed "s#__CONNECT_SRC__#$origin $ws#" nginx.conf.template > /app/nginx.conf

FROM nginxinc/nginx-unprivileged:1.29-alpine@sha256:0c79d56aee561a1d81c63f00eee5fb5fe29279560cdc55e91425133104c7fbe6
COPY --from=build /app/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
USER 101:101
EXPOSE 8080
