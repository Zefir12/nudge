import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, describe, expect, it, vi } from 'vite-plus/test';
import type { Deployment } from '../api/client';
import { stubApi } from '../test-utils';
import RolloutCard from './RolloutCard.vue';

const props = { deployment: { name: 'game', environment: 1, stack: 'web' } as Deployment };
const path = '/deployments/game/rollout';
const env = 'GET /environments/1';
const active = {
  phase: 'draining',
  mode: 'drain',
  source: 'blue',
  candidate: 'green',
  active: 'green',
  window: { deadline: '0001-01-01T00:00:00Z', zero_since: '0001-01-01T00:00:00Z' },
  updated_at: '2026-01-01T00:00:00Z',
};

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe('RolloutCard', () => {
  it('starts against a linked host, drops the credentials and marks the deployment managed', async () => {
    const fetch = stubApi({
      [env]: { body: { kind: 'local' } },
      ['GET ' + path]: { body: { phase: 'idle' } },
      [env + '/stacks/web/exposures']: {
        body: [{ enabled: true, service: 'api', host_id: 7, domain_names: ['game.example.org'] }],
      },
      [env + '/networks']: { body: [{ name: 'bridge' }, { name: 'npm' }] },
      ['POST ' + path]: { body: active, status: 202 },
    });
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    const w = mount(RolloutCard, { props });
    await flushPromises();
    await w
      .findAll('button')
      .find((b) => b.text() === 'New rollout')!
      .trigger('click');
    await flushPromises();
    expect(w.text()).not.toContain('bridge');
    for (const [k, v] of Object.entries({
      network: 'npm',
      mode: 'handoff',
      source_id: 'blue',
      compose: 'services: {}',
      source_origin: 'https://blue',
      target_origin: 'https://green',
      source_token: 'secret1',
      target_token: 'secret2',
    })) {
      await w.get('[name="' + k + '"]').setValue(v);
    }
    await w.get('form').trigger('submit');
    await flushPromises();
    const request = fetch.mock.calls.find(([, init]) => init?.method === 'POST');
    expect(JSON.parse(String(request?.[1]?.body))).toMatchObject({
      mode: 'handoff',
      host_id: 7,
      service: 'api',
      domain: 'game.example.org',
      network: 'npm',
      source_token: 'secret1',
      target_token: 'secret2',
      max_seconds: 0,
    });
    expect(w.find('[type="password"]').exists()).toBe(false);
    expect(w.emitted('managed')?.at(-1)).toEqual([true]);
    expect(w.text()).toContain('Unknown');
    w.unmount();
  });
  it('polls activity, confirms forced expiry and sends the current candidate only', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    let reads = 0;
    const fetch = stubApi({
      [env]: { body: { kind: 'local' } },
      ['GET ' + path]: () => ({
        body:
          ++reads === 1
            ? active
            : { ...active, activity: { sessions: 83, requests: 1, websockets: 4, jobs: 0 } },
      }),
      ['PATCH ' + path]: { body: { ...active, phase: 'retiring' } },
    });
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const w = mount(RolloutCard, { props });
    await flushPromises();
    await vi.advanceTimersByTimeAsync(5000);
    await flushPromises();
    expect(w.text()).toContain('83');
    const finish = w.findAll('button').find((b) => b.text() === 'Finish drain now')!;
    await finish.trigger('click');
    expect(fetch.mock.calls.some(([, init]) => init?.method === 'PATCH')).toBe(false);
    confirm.mockReturnValue(true);
    await finish.trigger('click');
    await flushPromises();
    expect(JSON.parse(String(fetch.mock.calls.at(-1)?.[1]?.body))).toEqual({
      candidate: 'green',
      seconds: 0,
    });
    expect(w.get('[role="status"]').text()).toBe('retiring');
    w.unmount();
    await vi.advanceTimersByTimeAsync(5000);
    expect(reads).toBe(2);
  });
  it('does not request rollout details on remote hosts', async () => {
    const fetch = stubApi({ [env]: { body: { kind: 'agent' } } });
    const w = mount(RolloutCard, { props });
    await flushPromises();
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(w.find('section').exists()).toBe(false);
    w.unmount();
  });
});
