import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, expect, it, vi } from 'vite-plus/test';
import { stubApi } from '../test-utils';
import NpmSettingsPanel from './NpmSettingsPanel.vue';

afterEach(() => {
  vi.unstubAllGlobals();
});

it('tests saved credentials and requires a new password after changing the destination', async () => {
  const cfg = { url: 'https://npm.example.org', identity: 'admin@example.org' };
  const fetch = stubApi({
    'GET /environments/7/npm': { body: cfg },
    'POST /environments/7/npm/test': { body: cfg },
    'PUT /environments/7/npm': { body: { ...cfg, url: 'https://new.example.org' } },
  });
  const panel = mount(NpmSettingsPanel, { attachTo: document.body, props: { env: 7 } });
  panel.get('details').element.open = true;
  await panel.get('details').trigger('toggle');
  await flushPromises();
  const password = panel.get('input[type=password]');
  expect(password.attributes('required')).toBeUndefined();
  await panel.get('button[value=test]').trigger('click');
  await flushPromises();
  expect(fetch.mock.calls[1]?.[1]?.body).toBe(JSON.stringify(cfg));
  expect(panel.text()).toContain('No changes saved');
  await panel.get('input[type=url]').setValue('https://new.example.org');
  expect(password.attributes('required')).toBeDefined();
  await password.setValue('temporary');
  await panel.get('button[value=save]').trigger('click');
  await flushPromises();
  expect(panel.text()).toContain('Connected and saved');
  expect((password.element as HTMLInputElement).value).toBe('');
  panel.unmount();
});
