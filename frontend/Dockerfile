FROM node:22-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
# src/components/Manual.tsx imports the manual as ../../../docs, that is /docs from /app/src/components
COPY --from=docs STAFF_MANUAL.md WORKER_MANUAL_UZ.md /docs/
COPY --from=docs manual /docs/manual
RUN npm run build

FROM nginx:1.27-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 80
