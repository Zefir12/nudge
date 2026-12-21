import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, expect, it, vi } from 'vite-plus/test';
import { createMemoryHistory } from 'vue-router';
import { createAppRouter } from '../router';
import { currentUser } from '../session';
import { admin, stubApi } from '../test-utils';
import RoutingView from './RoutingView.vue';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});
it('edits a redirect, validates stream protocols and confirms 404 deletion', async () => {
  currentUser.value = admin;
  const base = '/environments/1/npm/routing/';
  const redirect = {
    id: 1,
    domain_names: ['old.test'],
    forward_scheme: 'https',
    forward_http_code: 308,
    forward_domain_name: 'new.test',
    preserve_path: true,
    advanced_config: 'add_header X-Test yes;',
    certificate_id: 7,
  };
  const fetch = stubApi({
    ['GET ' + base + 'redirection-hosts']: { body: [redirect] },
    ['PUT ' + base + 'redirection-hosts/1']: { body: redirect },
    ['GET ' + base + 'streams']: { body: [] },
    ['POST ' + base + 'streams']: { body: { id: 3 } },
    ['GET ' + base + 'dead-hosts']: { body: [{ id: 2, domain_names: ['gone.test'] }] },
    ['DELETE ' + base + 'dead-hosts/2']: { status: 204 },
    'GET /environments/1/npm/certificates': { body: [] },
  });
  const router = createAppRouter(createMemoryHistory());
  await router.push('/env/1/routing');
  const w = mount(RoutingView, { global: { plugins: [router] } });
  await flushPromises();
  async function click(text: string) {
    const b = w.findAll('button').find((b) => b.text() === text);
    if (!b) throw new Error('Missing ' + text);
    await b.trigger('click');
    await flushPromises();
  }
  async function submit() {
    await w.get('form').trigger('submit');
    await flushPromises();
  }
  await click('Edit');
  await w.get('[name=target]').setValue('other.test');
  await submit();
  const body = (method: string) =>
    JSON.parse(String(fetch.mock.calls.find(([, init]) => init?.method === method)?.[1]?.body));
  expect(body('PUT')).toMatchObject({
    forward_domain_name: 'other.test',
    forward_http_code: 308,
    preserve_path: true,
    certificate_id: 7,
    advanced_config: redirect.advanced_config,
  });
  await click('Streams');
  await click('New stream');
  await w.get('[name=target]').setValue('game');
  await w.get('[name=tcp]').setValue(false);
  await submit();
  expect(w.get('[role=alert]').text()).toContain('UDP');
  await w.get('[name=udp]').setValue(true);
  await submit();
  expect(body('POST')).toMatchObject({
    tcp_forwarding: false,
    udp_forwarding: true,
    forwarding_host: 'game',
  });
  await click('404 hosts');
  expect(w.text()).toContain('gone.test');
  vi.spyOn(window, 'confirm').mockReturnValue(true);
  await click('Delete');
  expect(fetch.mock.calls.find(([, init]) => init?.method === 'DELETE')?.[0]).toContain('/dead-hosts/2');
});
