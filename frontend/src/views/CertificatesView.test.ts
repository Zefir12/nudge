import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, expect, it, vi } from 'vite-plus/test';
import { createMemoryHistory } from 'vue-router';
import { createAppRouter } from '../router';
import { currentUser } from '../session';
import { admin, stubApi, type Routes } from '../test-utils';
import CertificatesView from './CertificatesView.vue';

const base = '/environments/1/npm/certificates';
const cert = {
  id: 7,
  nice_name: 'Web',
  domain_names: ['example.org'],
  provider: 'letsencrypt',
  expires_on: '2026-07-14T00:00:00Z',
};
async function setup(extra: Routes = {}) {
  currentUser.value = admin;
  const fetch = stubApi({
    ['GET ' + base]: {
      body: [cert, { ...cert, id: 8, provider: 'other', expires_on: '2026-06-30T00:00:00Z' }],
    },
    ['GET ' + base + '/dns-providers']: {
      body: [{ id: 'cloudflare', name: 'Cloudflare', fields: ['dns_cloudflare_api_token'] }],
    },
    ['POST ' + base]: { body: { id: 9 }, status: 201 },
    ...extra,
  });
  const router = createAppRouter(createMemoryHistory());
  await router.push('/env/1/certificates');
  const wrapper = mount(CertificatesView, { global: { plugins: [router] } });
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
  vi.useRealTimers();
});

it('rejects HTTP wildcard requests and sends Cloudflare DNS parameters without retaining the form', async () => {
  const { wrapper, fetch, click } = await setup();
  await click('New certificate');
  await wrapper.get('[name=domains]').setValue('*.example.org, example.org');
  await wrapper.get('form').trigger('submit');
  expect(wrapper.get('[role=alert]').text()).toContain('DNS');
  expect(fetch.mock.calls).toHaveLength(1);
  await wrapper.get('[name=method]').setValue('dns');
  await flushPromises();
  await wrapper.get('[name=dns_provider]').setValue('cloudflare');
  expect(wrapper.get('textarea').attributes('placeholder')).toContain('dns_cloudflare_api_token');
  await wrapper.get('textarea').setValue('dns_cloudflare_api_token = dummy');
  await wrapper.get('[name=propagation]').setValue('60');
  await wrapper.get('form').trigger('submit');
  await flushPromises();
  const request = fetch.mock.calls.find(([, init]) => init?.method === 'POST');
  expect(JSON.parse(String(request?.[1]?.body))).toEqual({
    provider: 'letsencrypt',
    domain_names: ['*.example.org', 'example.org'],
    dns_provider: 'cloudflare',
    dns_provider_credentials: 'dns_cloudflare_api_token = dummy',
    propagation_seconds: 60,
  });
  expect(wrapper.find('form').exists()).toBe(false);
});
it('shows expiry, permits renewal only for Let’s Encrypt and confirms deletion', async () => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-07-01T00:00:00Z'));
  const { wrapper, fetch, click } = await setup({
    ['POST ' + base + '/7/renew']: { status: 502, body: { error: 'Renewal failed' } },
    ['DELETE ' + base + '/7']: { status: 204 },
  });
  expect(wrapper.text()).toContain('Expiring');
  expect(wrapper.text()).toContain('Expired');
  expect(wrapper.findAll('button').filter((b) => b.text() === 'Renew')).toHaveLength(1);
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true);
  await click('Renew');
  expect(wrapper.get('[role=alert]').text()).toContain('Renewal failed');
  confirm.mockReturnValue(false);
  await click('Delete');
  expect(fetch.mock.calls.some(([, init]) => init?.method === 'DELETE')).toBe(false);
  confirm.mockReturnValue(true);
  await click('Delete');
  expect(fetch.mock.calls.some(([, init]) => init?.method === 'DELETE')).toBe(true);
});
it('requires a certificate and private key for custom uploads', async () => {
  const { wrapper, click, fetch } = await setup();
  await click('New certificate');
  await wrapper.get('[name=method]').setValue('other');
  await wrapper.get('form').trigger('submit');
  await flushPromises();
  expect(wrapper.get('[role=alert]').text()).toContain('private key');
  expect(fetch.mock.calls).toHaveLength(1);
});
