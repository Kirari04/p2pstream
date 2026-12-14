import { createRouter, createWebHashHistory, type RouteRecordRaw } from 'vue-router';

const Overview = () => import('./views/Overview.vue');
const Diagnostics = () => import('./views/Diagnostics.vue');
const Traffic = () => import('./views/Traffic.vue');
const Monitor = () => import('./views/Monitor.vue');
const AgentHealth = () => import('./views/AgentHealth.vue');
const AgentUpdates = () => import('./views/AgentUpdates.vue');
const Settings = () => import('./views/Settings.vue');
const SettingsManagementTlsRotation = () => import('./views/SettingsManagementTlsRotation.vue');
const SettingsApiTokens = () => import('./views/SettingsApiTokens.vue');
const SettingsEnvironments = () => import('./views/SettingsEnvironments.vue');
const SettingsManagementTls = () => import('./views/SettingsManagementTls.vue');
const ProxyConfig = () => import('./views/ProxyConfig.vue');
const TrafficPolicies = () => import('./views/TrafficPolicies.vue');
const ResponseTemplates = () => import('./views/ResponseTemplates.vue');
const TlsConfig = () => import('./views/TlsConfig.vue');
const NotFound = () => import('./views/NotFound.vue');

const routes: RouteRecordRaw[] = [
  { path: '/', redirect: '/overview' },
  { path: '/overview', name: 'overview', component: Overview },
  {
    path: '/monitor',
    component: Monitor,
    redirect: '/monitor/traffic',
    children: [
      { path: 'traffic', name: 'monitor-traffic', component: Traffic },
      { path: 'diagnostics', redirect: '/monitor/diagnostics/overview' },
      {
        path: 'diagnostics/:section(overview|retries|failures|samples)',
        name: 'monitor-diagnostics',
        component: Diagnostics,
      },
      { path: ':pathMatch(.*)*', redirect: '/monitor/traffic' },
    ],
  },
  { path: '/agent/updates', name: 'agent-updates', component: AgentUpdates },
  { path: '/agent/:section(fleet|activity)?', name: 'agent', component: AgentHealth },
  {
    path: '/settings',
    component: Settings,
    redirect: '/settings/environments',
    children: [
      { path: 'environments', name: 'settings-environments', component: SettingsEnvironments },
      { path: 'api-tokens', name: 'settings-api-tokens', component: SettingsApiTokens },
      { path: 'server-updates', name: 'settings-server-updates', component: () => import('./views/SettingsServerUpdates.vue') },
      { path: 'management-tls', name: 'settings-management-tls', component: SettingsManagementTls },
      { path: 'management-tls/rotation', name: 'settings-management-tls-rotation', component: SettingsManagementTlsRotation },
    ],
  },
  { path: '/proxy', redirect: '/proxy/sites' },
  { path: '/proxy/routes', redirect: '/proxy/sites' },
  { path: '/proxy/:section(sites|listeners)', name: 'proxy', component: ProxyConfig },
  { path: '/proxy/:pathMatch(.*)*', redirect: '/proxy/sites' },
  { path: '/policies', redirect: '/policies/rate-limits' },
  // WAF rules live on the section path itself; the other WAF pages nest below
  // it. Only the waf section accepts a nested page.
  { path: '/policies/waf/rules', redirect: '/policies/waf' },
  { path: '/policies/visitor-identity', redirect: '/policies/waf/geoip' },
  {
    path: '/policies/:section(rate-limits|access|cache|retries|traffic-shaper)/:rest(.+)',
    redirect: (to) => `/policies/${String(to.params.section)}`,
  },
  {
    path: '/policies/:section(rate-limits|waf|access|cache|retries|traffic-shaper)/:wafSection(captcha-providers|geoip|trusted-proxies)?',
    name: 'policies',
    component: TrafficPolicies,
  },
  {
    path: '/policies/:pathMatch(.*)*',
    redirect: (to) => {
      const [section] = Array.isArray(to.params.pathMatch) ? to.params.pathMatch : [to.params.pathMatch];
      return section === 'waf' ? '/policies/waf' : '/policies/rate-limits';
    },
  },
  { path: '/templates', name: 'templates', component: ResponseTemplates },
  { path: '/tls', name: 'tls', component: TlsConfig },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: NotFound },
];

export const router = createRouter({
  history: createWebHashHistory(),
  routes,
});
