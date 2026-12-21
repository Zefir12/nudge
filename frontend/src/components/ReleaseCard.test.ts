import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, it, expect, vi } from 'vite-plus/test';
import { stubApi } from '../test-utils';
import ReleaseCard from './ReleaseCard.vue';
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});
it('previews the selected target and invalidates it on edits', async () => {
  stubApi({
    'GET /deployments/shop/targets': {
      body: {
        default: { name: 'default', environment: 1, stack: 'shop', variables: ['IMAGE'] },
        targets: [],
        groups: {},
      },
    },
    'GET /deployments/shop/releases': { body: [] },
    'POST /deployments/shop/preview': {
      body: [{ name: 'default', online: true, variables: [], variables_unchanged: true }],
    },
  });
  const w = mount(ReleaseCard, { props: { name: 'shop', admin: false, deploy: true } });
  async function click(text: string) {
    await w
      .findAll('button')
      .find((b) => b.text() === text)!
      .trigger('click');
    await flushPromises();
  }
  await click('View targets and history');
  expect(w.text()).not.toContain('Attach a stack');
  await w.get('input[type=checkbox]').setValue(true);
  await click('Preview release');
  expect(w.text()).toContain('Deploy 1 selected');
  await w.get('input[placeholder]').setValue('app:v2');
  expect(w.text()).not.toContain('Deploy 1 selected');
  w.unmount();
});

it('ignores a slower response for the previous environment', async () => {
  const fetch = stubApi({
    'GET /deployments/shop/targets': {
      body: {
        default: { name: 'default', stack: 'shop', environment: 1, variables: [] },
        targets: [],
        groups: {},
      },
    },
    'GET /deployments/shop/releases': { body: [] },
    'GET /environments': {
      body: [
        { id: 1, name: 'First' },
        { id: 2, name: 'Second' },
      ],
    },
    'GET /environments/2/stacks': { body: [{ name: 'current' }] },
  });
  const w = mount(ReleaseCard, { props: { name: 'shop', admin: true, deploy: true } });
  await w
    .findAll('button')
    .find((b) => b.text() === 'View targets and history')!
    .trigger('click');
  await flushPromises();
  let finish!: (r: Response) => void;
  fetch.mockImplementationOnce(
    () =>
      new Promise<Response>((resolve) => {
        finish = resolve;
      }),
  );
  const env = w.get('details select');
  await env.setValue('1');
  await env.setValue('2');
  await flushPromises();
  finish(new Response(JSON.stringify([{ name: 'stale' }])));
  await flushPromises();
  expect(w.get('details').text()).toContain('current');
  expect(w.get('details').text()).not.toContain('stale');
  w.unmount();
});
