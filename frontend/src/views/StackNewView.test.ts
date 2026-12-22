import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vite-plus/test';
import { createMemoryHistory } from 'vue-router';

import { createAppRouter } from '../router';
import { currentUser } from '../session';
import { admin, nextNavigation, stubApi, stubSockets } from '../test-utils';
import StackNewView from './StackNewView.vue';

beforeEach(() => {
  currentUser.value = admin;
  stubSockets();
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function mountView() {
  const router = createAppRouter(createMemoryHistory());
  await router.push('/env/1/new-stack');
  const wrapper = mount(StackNewView, { global: { plugins: [router] } });
  await flushPromises();
  return { wrapper, router };
}

describe('StackNewView', () => {
  it('creates a stack from a git repository, without a compose check', async () => {
    let created: unknown;
    stubApi({
      'POST /environments/1/stacks': (init) => {
        created = JSON.parse(init!.body as string);
        return { status: 201, body: {} };
      },
      'GET /git-credentials': { body: [] },
      'POST /environments/1/git/test': { body: { commit: 'abc' } },
      'POST /environments/1/git/scan': {
        body: {
          commit: 'abc',
          ref: 'main',
          default_branch: 'main',
          branches: ['main', 'develop'],
          tags: [],
          compose_files: ['compose.yaml'],
          env_files: [],
          truncated: false,
        },
      },
    });
    const { wrapper, router } = await mountView();
    const button = (text: string) => wrapper.findAll('button').find((b) => b.text() === text)!;
    await wrapper.find('input').setValue('web');
    await wrapper.find('input[value="git"]').setValue(true);
    await wrapper.find('input[placeholder^="https://"]').setValue('https://git.example.com/me/app.git');
    await wrapper.find('select').setValue('token');
    await wrapper.find('input[type="password"]').setValue('tok');
    expect(button('Create').attributes('disabled')).toBeDefined(); // the files come in step 2
    await button('Test').trigger('click');
    await flushPromises();
    await button('Next').trigger('click');
    await flushPromises();
    await wrapper.find('input[list$="-refs"]').setValue('develop');
    await wrapper.find('input[list$="-compose"]').setValue('compose.yaml');
    await flushPromises();
    const navigation = nextNavigation(router);
    await wrapper.find('form').trigger('submit');
    await flushPromises();
    expect(created).toEqual({
      name: 'web',
      env: '',
      git: {
        repo_url: 'https://git.example.com/me/app.git',
        ref: 'develop',
        compose_path: 'compose.yaml',
        env_path: '',
        env_example_path: '',
        auth: 'token',
        username: '',
        secret: 'tok',
        known_hosts: '',
        poll_seconds: 0,
      },
    });
    await navigation;
    expect(router.currentRoute.value.fullPath).toBe('/env/1/stacks/web');
  });

  it('checks the files, creates the stack and opens it', async () => {
    let created: unknown;
    stubApi({
      'POST /stacks/check': { body: { errors: [] } },
      'POST /environments/1/stacks': (init) => {
        created = JSON.parse(init!.body as string);
        return { status: 201, body: {} };
      },
    });
    const { wrapper, router } = await mountView();
    await wrapper.find('input').setValue('web');
    await wrapper.findAll('textarea')[1]!.setValue('TAG=1\n');
    const navigation = nextNavigation(router);
    await wrapper.find('form').trigger('submit');
    await flushPromises();
    expect(created).toEqual({
      name: 'web',
      compose: 'services:\n  app:\n    image: nginx:alpine\n    restart: unless-stopped\n',
      env: 'TAG=1\n',
    });
    await navigation;
    expect(router.currentRoute.value.fullPath).toBe('/env/1/stacks/web');
  });

  it('does not create a stack with YAML errors', async () => {
    const fetch = stubApi({});
    const { wrapper } = await mountView();
    await wrapper.find('input').setValue('web');
    await wrapper.findAll('textarea')[0]!.setValue('services: [\n');
    await wrapper.find('form').trigger('submit');
    await flushPromises();
    expect(fetch).not.toHaveBeenCalled();
  });

  it('shows the server error', async () => {
    stubApi({
      'POST /stacks/check': { body: { errors: [] } },
      'POST /environments/1/stacks': { status: 409, body: { error: 'a stack of that name exists' } },
    });
    const { wrapper } = await mountView();
    await wrapper.find('input').setValue('web');
    await wrapper.find('form').trigger('submit');
    await flushPromises();
    expect(wrapper.find('[role="alert"]').text()).toBe('a stack of that name exists');
  });
});
