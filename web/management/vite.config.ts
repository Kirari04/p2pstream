import { fileURLToPath, URL } from "node:url";
import { defineConfig, type ProxyOptions } from "vite";
import vue from "@vitejs/plugin-vue";

const managementProxyTarget = process.env.VITE_MANAGEMENT_PROXY_TARGET ?? "https://127.0.0.1:8081";
const managementProxySecure = process.env.VITE_MANAGEMENT_PROXY_SECURE === "true";

const managementProxy: ProxyOptions = {
  target: managementProxyTarget,
  secure: managementProxySecure,
  configure(proxy) {
    // Bridge local Vite HTTP to the management server's HTTPS connection
    // only for same-origin requests from this loopback development server.
    proxy.on("proxyReq", (outgoing, request) => {
      const host = request.headers.host;
      if (host && /^(127\.0\.0\.1|localhost):\d+$/.test(host)
        && request.headers["sec-fetch-site"] === "same-origin"
        && request.headers.origin === "http://" + host
        && managementProxyTarget.startsWith("https://")) {
        outgoing.setHeader("Origin", "https://" + host);
      }
    });
  },
};

export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    watch: {
      ignored: [
        "**/.impeccable/**",
        "**/docs-screenshots/**",
        "**/e2e/**",
        "**/e2e-isolated/**",
        "**/tests/**",
        "**/tmp/**",
      ],
    },
    proxy: {
      "/p2pstream.v1.AgentManagementService": managementProxy,
      "/environments/": managementProxy,
    },
  },
});
