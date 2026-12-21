import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, expect, it, vi } from 'vite-plus/test';
import { createMemoryHistory } from 'vue-router';
import { createAppRouter } from '../router';
import { currentUser } from '../session';
import { admin, stubApi, type Routes } from '../test-utils';
import ProxyHostsView from './ProxyHostsView.vue';

const base = '/environments/1/npm/proxy-hosts';
const host = {
  id: 4,
  domain_names: ['app.example.org'],
  forward_scheme: 'https',
  forward_host: 'web',
  forward_port: 443,
  meta: { nginx_online: true },
  enabled: true,
  locations: [
    {
      path: '/api',
      forward_scheme: 'http',
      forward_host: 'api',
      forward_port: 8080,
      forward_path: '/v2',
      advanced_config: 'proxy_buffering off;',
      access_list_id: 3,
    },
  ],
  certificate_id: 8,
  ssl_forced: true,
  advanced_config: 'add_header X-Test yes;',
};
async function setup(routes: Routes = {}) {
  currentUser.value = admin;
  const fetch = stubApi({
    ['GET ' + base]: { body: [host] },
    ['GET ' + base + '/4']: { body: { ...host, forward_host: 'updated' } },
    ['GET ' + base + '/choices']: {
      body: { certificates: [{ id: 8, nice_name: 'Wildcard' }], access_lists: [{ id: 3, name: 'Team' }] },
    },
    ...routes,
  });
  const router = createAppRouter(createMemoryHistory());
  await router.push('/env/1/proxy-hosts');
  const wrapper = mount(ProxyHostsView, { global: { plugins: [router] } });
  await flushPromises();
  async function click(label: string) {
    const button = wrapper.findAll('button').find((b) => b.text() === label);
    if (!button) throw new Error('Missing button ' + label);
    await button.trigger('click');
    await flushPromises();
  }
  return { wrapper, fetch, click, router };
}
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it('reloads details and keeps custom locations, SSL and advanced settings when editing', async () => {
  const { wrapper, click, fetch } = await setup({ ['PUT ' + base + '/4']: { body: host } });
  await click('Edit');
  expect(wrapper.get('input[required]:not([placeholder])').element).toHaveProperty('value', 'updated');
  await click('Custom locations');
  expect(wrapper.text()).toContain('Team');
  await click('SSL');
  expect(wrapper.text()).toContain('Wildcard');
  await click('Advanced');
  await wrapper.get('textarea').setValue('proxy_read_timeout 60s;');
  await wrapper.get('form').trigger('submit');
  await flushPromises();
  const body = fetch.mock.calls.find(([, init]) => init?.method === 'PUT')?.[1]?.body;
  expect(JSON.parse(String(body))).toMatchObject({
    locations: host.locations,
    certificate_id: 8,
    ssl_forced: true,
    advanced_config: 'proxy_read_timeout 60s;',
  });
  expect(wrapper.find('form').exists()).toBe(false);
});
it('keeps new host fields when NPM rejects a save and resets the editor on environment changes', async () => {
  const { wrapper, click, router } = await setup({
    ['POST ' + base]: { status: 409, body: { error: 'Domain conflict' } },
    'GET /environments/2/npm/proxy-hosts': { body: [] },
  });
  await click('New proxy host');
  await wrapper.get('input[placeholder]').setValue('new.example.org');
  await wrapper.get('input[required]:not([placeholder])').setValue('app');
  await wrapper.get('form').trigger('submit');
  await flushPromises();
  expect(wrapper.get('[role=alert]').text()).toContain('Domain conflict');
  expect(wrapper.get('input[placeholder]').element).toHaveProperty('value', 'new.example.org');
  await router.push('/env/2/proxy-hosts');
  await flushPromises();
  expect(wrapper.find('form').exists()).toBe(false);
  expect(wrapper.text()).toContain('No proxy hosts');
});
it('refreshes after disabling and asks before deleting', async () => {
  let enabled = true;
  const { wrapper, click, fetch } = await setup({
    ['GET ' + base]: () => ({ body: [{ ...host, enabled }] }),
    ['POST ' + base + '/4/disable']: () => {
      enabled = false;
      return { status: 204 };
    },
  });
  await click('Disable');
  expect(wrapper.text()).toContain('Disabled');
  vi.spyOn(window, 'confirm').mockReturnValue(false);
  await click('Delete');
  expect(fetch.mock.calls.some(([, init]) => init?.method === 'DELETE')).toBe(false);
});
