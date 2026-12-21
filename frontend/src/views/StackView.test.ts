import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vite-plus/test';
import { h } from 'vue';
import { createMemoryHistory, RouterView } from 'vue-router';

import { createAppRouter } from '../router';
import { currentUser } from '../session';
import { admin, stubApi, stubSockets, type FakeWebSocket } from '../test-utils';

let sockets: FakeWebSocket[];

beforeEach(() => {
  currentUser.value = admin;
  sockets = stubSockets();
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const ctr = (id: string, name: string, state: string) => ({
  id,
  name,
  image: 'nginx:alpine',
  image_id: '',
  command: '',
  created_at: null,
  state,
  status: state === 'running' ? 'Up 2 minutes' : 'Exited (0)',
  health: '',
  ports: [],
  labels: {},
  networks: [],
  mounts: [],
});

const compose = 'services:\n  app:\n    image: nginx\n  worker:\n    image: busybox\n';
const web = () => ({
  name: 'web',
  containers: 2,
  running: 1,
  compose,
  env: 'TAG=1\n',
  services: [
    { name: 'app', containers: [ctr('a1', 'web-app-1', 'running'), ctr('a2', 'web-app-2', 'exited')] },
    { name: 'old', containers: [] },
  ],
});

async function mountView() {
  const router = createAppRouter(createMemoryHistory());
  await router.push('/env/1/stacks/web');
  // Through a RouterView, as in the app: onBeforeRouteLeave needs a matched route record.
  const wrapper = mount({ render: () => h(RouterView) }, { global: { plugins: [router] } });
  await flushPromises();
  return { wrapper, router };
}

const button = (wrapper: ReturnType<typeof mount>, text: string) =>
  wrapper.findAll('button').find((b) => b.text() === text)!;

describe('StackView', () => {
  const gitWeb = () => ({
    ...web(),
    git: {
      repo_url: 'https://git.example.com/me/app.git',
      ref: 'main',
      compose_path: 'compose.yaml',
      env_path: '',
      env_example_path: '',
      auth: 'token',
      username: '',
      known_hosts: '',
      poll_seconds: 300,
      commit: '9fceb02d0ae598e95dc970b74767f19372d61af8',
      last_error: 'the repository refused the credentials',
    },
  });

  it('shows a git stack: its commit and last error, with compose read-only', async () => {
    stubApi({ 'GET /environments/1/stacks/web': { body: gitWeb() } });
    const { wrapper } = await mountView();
    expect(wrapper.text()).toContain('9fceb02d0ae5');
    expect(wrapper.text()).not.toContain('9fceb02d0ae598');
    expect(wrapper.text()).toContain('the repository refused the credentials');
    expect(wrapper.text()).toContain('every 5 min');
    const [composeArea, envArea] = wrapper.findAll('textarea');
    expect(composeArea!.attributes('disabled')).toBeDefined();
    expect(envArea!.attributes('disabled')).toBeUndefined();
  });

  it('pulls and deploys, streaming compose output', async () => {
    const lines = [{ stream: 'stdout', line: 'pulled commit 9fceb02d0ae5' }, { exit_code: 0 }];
    let pulled = false;
    stubApi({
      'GET /environments/1/stacks/web': { body: gitWeb() },
      'POST /environments/1/stacks/web/git/pull': () => {
        pulled = true;
        return { raw: lines.map((l) => JSON.stringify(l)).join('\n') + '\n' };
      },
    });
    const { wrapper } = await mountView();
    await button(wrapper, 'Pull and deploy').trigger('click');
    await flushPromises();
    expect(pulled).toBe(true);
    expect(wrapper.text()).toContain('pulled commit 9fceb02d0ae5');
    expect(wrapper.text()).toContain('Pull and deploy finished.');
  });

  it('connects a plain stack to a repository, sending no empty secret', async () => {
    let sent: Record<string, unknown> = {};
    stubApi({
      'GET /environments/1/stacks/web': { body: web() },
      'PUT /environments/1/stacks/web/git': (init) => {
        sent = JSON.parse(init!.body as string);
        return { body: {} };
      },
    });
    const { wrapper } = await mountView();
    await button(wrapper, 'Connect a repository').trigger('click');
    await wrapper.find('input[placeholder^="https://"]').setValue('https://git.example.com/me/app.git');
    await wrapper.find('form.files').trigger('submit');
    await flushPromises();
    expect(sent.repo_url).toBe('https://git.example.com/me/app.git');
    expect('secret' in sent).toBe(false);
    expect(wrapper.find('input[placeholder^="https://"]').exists()).toBe(false);
  });

  it('shows why a source was refused and keeps the form', async () => {
    stubApi({
      'GET /environments/1/stacks/web': { body: gitWeb() },
      'PUT /environments/1/stacks/web/git': { status: 400, body: { error: 'enter the token or key again' } },
    });
    const { wrapper } = await mountView();
    await button(wrapper, 'Change source').trigger('click');
    await wrapper.find('form.files').trigger('submit');
    await flushPromises();
    expect(wrapper.text()).toContain('enter the token or key again');
    expect(wrapper.find('input[placeholder^="https://"]').exists()).toBe(true);
  });

  it('detaches after a confirm', async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    let detached = false;
    stubApi({
      'GET /environments/1/stacks/web': { body: gitWeb() },
      'DELETE /environments/1/stacks/web/git': () => {
        detached = true;
        return { status: 204 };
      },
    });
    const { wrapper } = await mountView();
    await button(wrapper, 'Detach').trigger('click');
    await flushPromises();
    expect(detached).toBe(true);
  });

  it('shows the services with their containers and follows their logs', async () => {
    stubApi({ 'GET /environments/1/stacks/web': { body: web() } });
    const { wrapper } = await mountView();
    const rows = wrapper.findAll('tbody tr').map((r) =>
      r
        .findAll('td')
        .slice(0, 3)
        .map((c) => c.text()),
    );
    expect(rows).toEqual([
      ['app', 'web-app-1', 'running'],
      ['', 'web-app-2', 'exited'],
      ['worker', 'not created'],
      ['old', 'not created'],
    ]);
    expect(wrapper.find('tbody a').attributes('href')).toBe('/env/1/containers/a1');
    const logs = sockets.filter((s) => s.url.includes('/logs'));
    expect(logs.map((s) => new URL(s.url).pathname)).toEqual([
      '/api/v1/environments/1/containers/a1/logs',
      '/api/v1/environments/1/containers/a2/logs',
    ]);
    // Down is possible, deleting isn't while there are containers.
    expect(button(wrapper, 'Delete stack')).toBeUndefined();
  });

  it('updates, shows compose output and the update history', async () => {
    let updated = false;
    stubApi({
      'GET /environments/1/stacks/web': { body: web() },
      'GET /environments/1/updates/history?kind=stack&target=web': () => ({
        body: updated
          ? [
              {
                id: 1,
                kind: 'stack',
                target: 'web',
                service: 'app',
                image: 'ghcr.io/o/app:v1',
                old_image_id: 'sha256:aaaaaaaaaaaaaaaa',
                old_digest: 'sha256:old',
                new_image_id: 'sha256:bbbbbbbbbbbbbbbb',
                new_digest: 'sha256:new',
                user: 'admin',
                time: '2026-10-24T12:00:00Z',
              },
            ]
          : [],
      }),
      'POST /environments/1/stacks/web/update': () => {
        updated = true;
        return {
          raw: '{"stream":"stderr","line":" Container web-app-1  Started"}\n{"exit_code":0}\n',
        };
      },
    });
    const { wrapper } = await mountView();
    expect(wrapper.text()).not.toContain('Updates');
    await button(wrapper, 'Update').trigger('click');
    await flushPromises();
    expect(wrapper.find('.output').text()).toBe('Container web-app-1  Started');
    expect(wrapper.text()).toContain('Update finished.');
    expect(wrapper.text()).toContain('Updates');
    expect(wrapper.text()).toContain('aaaaaaaaaaaa (sha256:old)');
    expect(wrapper.text()).toContain('bbbbbbbbbbbb (sha256:new)');
  });

  it("shows the stack's deploy webhooks", async () => {
    stubApi({
      'GET /environments/1/stacks/web': { body: web() },
      'GET /environments/1/webhooks?stack=web': {
        body: [
          { id: 'K3abc', name: 'ci-hook', kind: 'stack', target: 'web', tag_filter: '', last_status: '' },
        ],
      },
    });
    const { wrapper } = await mountView();
    expect(wrapper.text()).toContain('Deploy webhooks');
    expect(wrapper.text()).toContain('ci-hook');
  });

  it('deploys without pulling', async () => {
    let body: unknown;
    stubApi({
      'GET /environments/1/stacks/web': { body: web() },
      'POST /environments/1/stacks/web/up': (init) => {
        body = JSON.parse(init!.body as string);
        return { raw: '{"exit_code":0}\n' };
      },
    });
    const { wrapper } = await mountView();
    await button(wrapper, 'Deploy').trigger('click');
    await flushPromises();
    expect(body).toEqual({ pull: false });
    expect(wrapper.text()).toContain('Deploy finished.');
  });

  it('reports a failed deploy', async () => {
    stubApi({
      'GET /environments/1/stacks/web': { body: web() },
      'POST /environments/1/stacks/web/up': {
        raw: '{"stream":"stderr","line":"pull access denied"}\n{"exit_code":1}\n',
      },
    });
    const { wrapper } = await mountView();
    await button(wrapper, 'Deploy').trigger('click');
    await flushPromises();
    expect(wrapper.text()).toContain('Deploy failed: compose exited with code 1.');
  });

  it('keeps the page and its log streams when a refresh fails', async () => {
    let gets = 0;
    stubApi({
      'GET /environments/1/stacks/web': () =>
        ++gets === 1 ? { body: web() } : { status: 502, body: { error: 'environment unreachable' } },
      'POST /environments/1/stacks/web/up': { raw: '{"exit_code":0}\n' },
    });
    const { wrapper } = await mountView();
    await button(wrapper, 'Deploy').trigger('click');
    await flushPromises();
    expect(gets).toBe(2);
    expect(wrapper.text()).toContain("Couldn't refresh the stack: environment unreachable");
    expect(wrapper.findAll('tbody tr')).toHaveLength(4);
    expect(sockets.filter((s) => s.url.includes('/logs')).every((s) => !s.closed)).toBe(true);
  });

  it('takes the stack down after a confirm', async () => {
    let body: unknown;
    stubApi({
      'GET /environments/1/stacks/web': { body: web() },
      'POST /environments/1/stacks/web/down': (init) => {
        body = JSON.parse(init!.body as string);
        return { raw: '{"exit_code":0}\n' };
      },
    });
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const { wrapper } = await mountView();
    await button(wrapper, 'Down').trigger('click');
    expect(body).toBeUndefined();
    confirm.mockReturnValue(true);
    await wrapper.find('.actions input[type="checkbox"]').setValue(true);
    await button(wrapper, 'Down').trigger('click');
    await flushPromises();
    expect(confirm.mock.calls[1]![0]).toContain('volumes');
    expect(body).toEqual({ volumes: true });
  });

  it('saves edited files', async () => {
    let saved: unknown;
    stubApi({
      'GET /environments/1/stacks/web': { body: web() },
      'POST /stacks/check': { body: { errors: [] } },
      'PUT /environments/1/stacks/web': (init) => {
        saved = JSON.parse(init!.body as string);
        return { status: 204 };
      },
    });
    const { wrapper } = await mountView();
    const [composeArea] = wrapper.findAll('textarea');
    expect((composeArea!.element as HTMLTextAreaElement).value).toBe(compose);
    expect(button(wrapper, 'Save').attributes('disabled')).toBeDefined();

    await composeArea!.setValue('services:\n  app:\n    image: nginx:1\n');
    expect(wrapper.text()).toContain('Unsaved changes.');
    await wrapper.find('form.files').trigger('submit');
    await flushPromises();
    expect(saved).toEqual({ compose: 'services:\n  app:\n    image: nginx:1\n', env: 'TAG=1\n' });
    expect(wrapper.text()).toContain('Saved.');
  });

  it('deletes a stack that is down', async () => {
    const down = { ...web(), containers: 0, running: 0, services: [] };
    const fetch = stubApi({
      'GET /environments/1/stacks/web': { body: down },
      'DELETE /environments/1/stacks/web': { status: 204 },
      'GET /environments/1/stacks': { body: [] },
    });
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    const { wrapper, router } = await mountView();
    expect(button(wrapper, 'Down').attributes('disabled')).toBeDefined();
    const navigation = new Promise<void>((resolve) => {
      const stop = router.afterEach(() => {
        stop();
        resolve();
      });
    });
    await button(wrapper, 'Delete stack').trigger('click');
    await flushPromises();
    expect(fetch.mock.calls.some(([, init]) => init?.method === 'DELETE')).toBe(true);
    await navigation;
    expect(router.currentRoute.value.fullPath).toBe('/env/1/stacks');
  });
});

it('exposes services by network or published port and reuses a certificate after partial failure', async () => {
  const stack = web();
  const app = stack.services[0]!;
  const ctrWithPort = {
    ...app.containers[0]!,
    ports: [{ private_port: 8080, public_port: 9080, host_ip: '0.0.0.0', protocol: 'tcp' }],
  };
  const inputs: Record<string, unknown>[] = [];
  const path = '/environments/1/stacks/web/exposures';
  stubApi({
    'GET /environments/1/stacks/web': {
      body: { ...stack, env: 'SECRET=hidden', services: [{ name: 'app', containers: [ctrWithPort] }] },
    },
    'GET /environments/1/npm/proxy-hosts/choices': { body: { certificates: [], access_lists: [] } },
    ['GET ' + path]: () => ({
      body:
        inputs.length === 2
          ? [
              {
                host_id: 5,
                certificate_id: 7,
                service: 'app',
                domain_names: ['external.example.org'],
                enabled: true,
                forward_host: '192.0.2.1',
                forward_port: 9080,
                certificate_status: 'expiring',
              },
            ]
          : [],
    }),
    ['POST ' + path]: (init) => {
      inputs.push(JSON.parse(String(init?.body)));
      return inputs.length === 1
        ? { status: 502, body: { error: 'Certificate #7 is available', fields: { certificate_id: '7' } } }
        : { status: 201, body: { certificate_id: 7, host_id: 5 } };
    },
  });
  const { wrapper } = await mountView();
  await button(wrapper, 'Expose this service').trigger('click');
  await flushPromises();
  const form = wrapper.get('input[name=domain]').element.closest('form')!;
  const input = (key: string) => wrapper.get('input[name=' + key + ']');
  expect(input('host').element).toHaveProperty('value', 'web-app-1');
  expect(input('port').element).toHaveProperty('value', '8080');
  await input('domain').setValue('app.example.org');
  await wrapper.get('select[name=mode]').setValue('published');
  expect(input('port').element).toHaveProperty('value', '9080');
  expect(input('host').element).toHaveProperty('value', '');
  await input('host').setValue('192.0.2.1');
  form.dispatchEvent(new Event('submit', { cancelable: true }));
  await flushPromises();
  expect(wrapper.text()).toContain('Certificate #7 is available');
  expect(wrapper.get('select[name=certificate]').element).toHaveProperty('value', '7');
  form.dispatchEvent(new Event('submit', { cancelable: true }));
  await flushPromises();
  expect(inputs[0]).toMatchObject({
    service: 'app',
    forward_host: '192.0.2.1',
    forward_port: 9080,
    certificate_id: 0,
  });
  expect(inputs[1]).toMatchObject({ certificate_id: 7 });
  expect(JSON.stringify(inputs)).not.toContain('hidden');
  expect(wrapper.text()).toContain('external.example.org');
  expect(wrapper.text()).toContain('Certificate expiring');
});
