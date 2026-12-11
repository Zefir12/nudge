import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vite-plus/test';
import { createMemoryHistory } from 'vue-router';

import { environments } from '../environments';
import { createAppRouter } from '../router';
import { currentUser } from '../session';
import { admin, stubApi, user } from '../test-utils';
import AppSidebar from './AppSidebar.vue';

const envs = [{ id: 1, name: 'local', kind: 'local', online: true, created_at: '', last_seen_at: null }];

beforeEach(() => {
  currentUser.value = admin;
  environments.value = null;
  stubApi({ 'GET /environments': { body: envs } });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

async function mountSidebar(path: string) {
  const router = createAppRouter(createMemoryHistory());
  await router.push(path);
  const wrapper = mount(AppSidebar, { global: { plugins: [router] } });
  await flushPromises();
  return wrapper;
}

const labels = (navs: ReturnType<Awaited<ReturnType<typeof mountSidebar>>['findAll']>) =>
  navs.map((a) => a.text());

describe('AppSidebar', () => {
  it('shows the account and the global pages', async () => {
    const wrapper = await mountSidebar('/env/1/containers');
    expect(wrapper.find('.account').text()).toContain('admin');
    expect(labels(wrapper.findAll('nav[aria-label="Global"] a'))).toEqual([
      'Dashboard',
      'Deployments',
      'Registries',
      'Notifications',
      'API tokens',
      'Users',
      'Single sign-on',
      'Audit log',
      'Backup',
    ]);
    // An environment's pages are in the top bar (EnvNav).
    expect(wrapper.find('a[href="/env/1/images"]').exists()).toBe(false);
  });

  it('shows a user only the pages open to users', async () => {
    currentUser.value = user;
    const wrapper = await mountSidebar('/deployments');
    expect(wrapper.find('.account .role').text()).toBe('User');
    expect(labels(wrapper.findAll('nav[aria-label="Global"] a'))).toEqual(['Deployments', 'API tokens']);
    expect(wrapper.find('.switcher').exists()).toBe(true);
  });

  it('shows the server version at the bottom', async () => {
    stubApi({
      'GET /environments': { body: envs },
      'GET /health': { body: { status: 'ok', version: 'v1.4.2' } },
    });
    const wrapper = await mountSidebar('/');
    expect(wrapper.find('.version').text()).toBe('nudge v1.4.2');
  });

  it('leaves out the version when health fails', async () => {
    const wrapper = await mountSidebar('/');
    expect(wrapper.find('.version').exists()).toBe(false);
  });

  it.each([
    { path: '/', want: ['Dashboard'] },
    { path: '/registries/3', want: ['Registries'] },
    { path: '/env/1/containers', want: [] },
  ])('marks $want active on $path', async ({ path, want }) => {
    const wrapper = await mountSidebar(path);
    expect(labels(wrapper.findAll('a[aria-current="page"]'))).toEqual(want);
  });

  it('asks to log out', async () => {
    const wrapper = await mountSidebar('/');
    await wrapper.find('button[aria-label="Log out"]').trigger('click');
    expect(wrapper.emitted('logout')).toHaveLength(1);
  });
});
