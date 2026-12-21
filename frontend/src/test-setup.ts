// Vitest setup for every test file (vite.config.ts test.setupFiles): no router navigation
// may outlive its test.
//
// Installing a router starts its initial navigation, and a click on a link starts another.
// When the session isn't stubbed, the guard aborts the initial one, and vue-router's
// install() catches that rejection with code that reads `process.env.NODE_ENV`. If the
// navigation settles after the file's last test, Vitest has already torn the environment
// down (`process` is gone from it), the catch throws "process is not defined" and the run
// fails with an unhandled rejection although every test passed. So every router a test
// creates is tracked, and after each test its navigations are awaited while the
// environment still exists.
import { afterEach, vi } from 'vite-plus/test';
import type { Router } from 'vue-router';

// Captured before any test installs fake timers, so the bound below runs in real time.
const realSetTimeout = globalThis.setTimeout;
const realClearTimeout = globalThis.clearTimeout;

// A navigation waits on stubbed fetches and lazy view chunks; one that takes longer than
// this waits on something that never resolves, and so can't settle after the test either.
const settleBound = 5000;

const pending = new Set<Promise<unknown>>();

// settled tracks a navigation by when it settles. The aborted initial navigation rejects
// isReady() before the test ends; tracking the bare promise would leave that rejection
// unhandled until afterEach. A push's caller still gets the original promise.
const noop = () => {};
const settled = (nav: Promise<unknown>) => pending.add(nav.then(noop, noop));

function track(router: Router): Router {
  // Importing router.ts also constructs an unused browser router in memory
  // history tests. Only install starts the implicit initial navigation.
  const install = router.install;
  router.install = (app) => {
    settled(router.isReady());
    install(app);
  };
  for (const method of ['push', 'replace'] as const) {
    const original = router[method];
    router[method] = (to) => {
      const nav = original(to);
      settled(nav);
      return nav;
    };
  }
  return router;
}

vi.mock('vue-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-router')>();
  return {
    ...actual,
    createRouter: (options: Parameters<typeof actual.createRouter>[0]) => track(actual.createRouter(options)),
  };
});

afterEach(async () => {
  // Navigations may start more navigations (a guard's redirect, a view's push on mount).
  while (pending.size > 0) {
    const navs = [...pending];
    pending.clear();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const bound = new Promise<void>((resolve) => (timer = realSetTimeout(resolve, settleBound)));
    await Promise.race([Promise.all(navs), bound]);
    realClearTimeout(timer);
  }
});
