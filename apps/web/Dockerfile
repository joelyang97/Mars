FROM node:24.15.0-bookworm-slim AS build
WORKDIR /src
ENV NPM_CONFIG_REGISTRY=https://registry.npmjs.org pnpm_config_node_linker=hoisted
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml .npmrc ./
COPY apps/web/package.json apps/web/
RUN npm install --global "$(node -p "require('./package.json').packageManager")" \
    && pnpm install --frozen-lockfile --ignore-scripts
COPY apps/web/ apps/web/
RUN pnpm build:web

FROM node:24.15.0-bookworm-slim
WORKDIR /app
ENV NODE_ENV=production NITRO_HOST=0.0.0.0 NITRO_PORT=3000
COPY --from=build /src/apps/web/.output/ ./
USER node
EXPOSE 3000
CMD ["node", "server/index.mjs"]
