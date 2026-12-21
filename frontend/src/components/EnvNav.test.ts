import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vite-plus/test';
import { createMemoryHistory } from 'vue-router';

import { environments } from '../environments';
import { createAppRouter } from '../router';
import { currentUser } from '../session';
import { admin, stubApi, user } from '../test-utils';
import EnvNav from './EnvNav.vue';

const envs = [
  { id: 1, name: 'local', kind: 'local' as const, online: true, created_at: '', last_seen_at: null },
];

beforeEach(() => {
  currentUser.value = admin;
  environments.value = envs;
  stubApi({});
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function mountNav(path: string, env = '1') {
  const router = createAppRouter(createMemoryHistory());
  await router.push(path);
  const wrapper = mount(EnvNav, { props: { env }, global: { plugins: [router] } });
  await flushPromises();
  return wrapper;
}

const pages = (w: Awaited<ReturnType<typeof mountNav>>) =>
  w.findAll('a').map((a) => a.attributes('aria-label'));

describe('EnvNav', () => {
  it("shows the environment's name and its pages as icons", async () => {
    const wrapper = await mountNav('/env/1/containers');
    expect(wrapper.find('.env-name').text()).toBe('local');
    expect(pages(wrapper)).toEqual([
      'Overview',
      'Stacks',
      'Proxy hosts',
      'Routing',
      'Certificates',
      'Containers',
      'Images',
      'Volumes',
      'Networks',
      'Events',
    ]);
    expect(wrapper.find('a[href="/env/1/images"]').attributes('title')).toBe('Images');
  });

  it('shows a user only the pages open to users', async () => {
    currentUser.value = user;
    const wrapper = await mountNav('/deployments');
    // No stacks or images, which stay with admins.
    expect(pages(wrapper)).toEqual(['Overview', 'Containers', 'Volumes', 'Networks', 'Events']);
  });

  it('falls back to the ID for an environment not loaded yet', async () => {
    environments.value = null;
    const wrapper = await mountNav('/', '7');
    expect(wrapper.find('.env-name').text()).toBe('7');
  });

  it.each([
    { path: '/env/1', want: ['Overview'] },
    { path: '/env/1/containers/abc', want: ['Containers'] },
    { path: '/env/1/new-stack', want: ['Stacks'] },
    { path: '/env/1/deploy', want: ['Containers'] },
    { path: '/env/1/containers/abc/redeploy', want: ['Containers'] },
    // The last environment's pages show outside it, none of them active.
    { path: '/deployments', want: [] },
  ])('marks $want active on $path', async ({ path, want }) => {
    const wrapper = await mountNav(path);
    const active = wrapper.findAll('a[aria-current="page"]');
    expect(active.map((a) => a.attributes('aria-label'))).toEqual(want);
  });

  it('shows every label when they fit', async () => {
    const wrapper = await mountNav('/env/1/containers');
    expect(wrapper.findAll('a').map((a) => a.text())).toEqual(pages(wrapper));
  });

  it('collapses only when the nav gets narrower than its content', async () => {
    let navWidth = 1000;
    let onResize = () => {};
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(cb: () => void) {
          onResize = cb;
        }
        observe() {}
        disconnect() {}
      },
    );
    const proto = HTMLElement.prototype;
    // The nav stretches; its max-content row needs 600px with every label.
    vi.spyOn(proto, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
      return this.classList.contains('env-nav') ? navWidth : 0;
    });
    vi.spyOn(proto, 'scrollWidth', 'get').mockImplementation(function (this: HTMLElement) {
      return this.classList.contains('row') ? 600 : navWidth;
    });
    const wrapper = await mountNav('/env/1/containers');
    const labels = () => wrapper.findAll('a .label').length;
    expect(labels()).toBe(pages(wrapper).length);
    navWidth = 700;
    onResize();
    await flushPromises();
    expect(labels()).toBe(pages(wrapper).length);
    navWidth = 500;
    onResize();
    await flushPromises();
    expect(labels()).toBe(1);
    navWidth = 650;
    onResize();
    await flushPromises();
    expect(labels()).toBe(pages(wrapper).length);
  });

  it("keeps only the open page's label when they don't fit", async () => {
    const proto = HTMLElement.prototype;
    vi.spyOn(proto, 'scrollWidth', 'get').mockReturnValue(900);
    vi.spyOn(proto, 'clientWidth', 'get').mockReturnValue(400);
    const wrapper = await mountNav('/env/1/containers');
    expect(wrapper.findAll('a .label').map((l) => l.text())).toEqual(['Containers']);
  });
});
