import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, describe, expect, it, vi } from 'vite-plus/test';
import { ref } from 'vue';

import { emptyStackGit, type GitCredential, type StackGitInput } from '../api/client';
import { stubApi } from '../test-utils';
import StackGitForm from './StackGitForm.vue';

const cred = (over: Partial<GitCredential> = {}): GitCredential => ({
  id: 7,
  name: 'git.example.com bot',
  auth: 'token',
  username: 'bot',
  created_at: '2026-12-01T12:00:00Z',
  ...over,
});

async function mountForm(input: StackGitInput, props: { hasSecret?: boolean; stack?: string } = {}) {
  const model = ref(input);
  const wrapper = mount(StackGitForm, {
    props: {
      env: '1',
      ...props,
      modelValue: model.value,
      'onUpdate:modelValue': (v: StackGitInput) => {
        model.value = v;
        void wrapper.setProps({ modelValue: v });
      },
    },
  });
  await flushPromises();
  return { wrapper, model };
}

const selects = (wrapper: Awaited<ReturnType<typeof mountForm>>['wrapper']) => wrapper.findAll('select');

describe('StackGitForm', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('picks the newest saved credential of the kind and takes its username', async () => {
    stubApi({
      'GET /git-credentials': {
        body: [cred(), cred({ id: 8, name: 'my key', auth: 'ssh', username: 'git' })],
      },
    });
    const { wrapper, model } = await mountForm({
      ...emptyStackGit(),
      repo_url: 'https://git.example.com/a.git',
    });
    await selects(wrapper)[0]!.setValue('token');
    await flushPromises();
    const picker = selects(wrapper)[1]!;
    expect(picker.findAll('option').map((o) => o.text())).toEqual([
      'git.example.com bot (bot)',
      'Enter a new one',
    ]);
    expect(model.value.credential_id).toBe(7);
    expect(model.value.username).toBe('bot');
    expect(wrapper.find('input[type="password"]').exists()).toBe(false);
    await picker.setValue('new');
    expect(model.value.credential_id).toBe(0);
    expect(wrapper.find('input[type="password"]').exists()).toBe(true);
  });

  it('keeps the stored credential when editing, and enters a new one without saved ones', async () => {
    stubApi({ 'GET /git-credentials': { body: [] } });
    const { wrapper, model } = await mountForm(
      { ...emptyStackGit(), repo_url: 'https://git.example.com/a.git', auth: 'token', credential_id: 3 },
      { hasSecret: true, stack: 'web' },
    );
    const picker = selects(wrapper)[1]!;
    expect((picker.element as HTMLSelectElement).value).toBe('stored');
    expect(model.value.credential_id).toBe(3);
    await picker.setValue('new');
    await wrapper.find('input[type="password"]').setValue('tok');
    expect(model.value.secret).toBe('tok');
  });

  it('tests the source and shows the answer', async () => {
    let sent: Record<string, unknown> = {};
    const replies = [
      { body: { commit: '0123456789abcdef' } },
      { status: 502, body: { error: 'the git server refused the credentials' } },
    ];
    stubApi({
      'GET /git-credentials': { body: [cred()] },
      'POST /environments/1/git/test': (init) => {
        sent = JSON.parse(init!.body as string);
        return replies.shift()!;
      },
    });
    const { wrapper } = await mountForm(
      { ...emptyStackGit(), repo_url: 'https://git.example.com/a.git', auth: 'token' },
      { stack: 'web' },
    );
    const test = wrapper.findAll('button').find((b) => b.text() === 'Test')!;
    await test.trigger('click');
    await flushPromises();
    expect(sent).toMatchObject({ repo_url: 'https://git.example.com/a.git', credential_id: 7, stack: 'web' });
    expect(sent).not.toHaveProperty('secret');
    expect(wrapper.text()).toContain('OK: the ref is at 0123456789ab');
    await test.trigger('click');
    await flushPromises();
    expect(wrapper.text()).toContain('refused the credentials');
  });

  it('scans the repository in step 2 and preselects only the default branch', async () => {
    let sent: Record<string, unknown> = {};
    stubApi({
      'GET /git-credentials': { body: [] },
      'POST /environments/1/git/scan': (init) => {
        sent = JSON.parse(init!.body as string);
        return {
          body: {
            commit: 'abc',
            ref: 'main',
            default_branch: 'main',
            branches: ['main', 'staging'],
            tags: ['v1'],
            compose_files: ['compose.yaml', 'deploy/compose.prod.yml'],
            env_files: ['deploy/app.env'],
            truncated: false,
          },
        };
      },
    });
    const { wrapper, model } = await mountForm({
      ...emptyStackGit(),
      repo_url: 'https://git.example.com/a.git',
    });
    const next = wrapper.findAll('button').find((b) => b.text() === 'Next')!;
    expect(next.attributes('disabled')).toBeUndefined(); // a public repository needs no test
    await next.trigger('click');
    await flushPromises();
    expect(sent).toMatchObject({ repo_url: 'https://git.example.com/a.git' });
    expect(wrapper.emitted('update:step')).toEqual([[2]]);
    expect(model.value.ref).toBe('main');
    expect(model.value.compose_path).toBe('');
    expect(model.value.env_path).toBe('');
    const options = (i: number) =>
      wrapper
        .findAll('datalist')
        [i]!.findAll('option')
        .map((o) => o.attributes('value'));
    expect(options(0)).toEqual(['main', 'staging', 'v1']);
    expect(options(1)).toEqual(['compose.yaml', 'deploy/compose.prod.yml']);
    expect(options(2)).toEqual(['deploy/app.env']);
  });

  it('needs a passing test before Next when logging in', async () => {
    stubApi({ 'GET /git-credentials': { body: [cred()] } });
    const { wrapper } = await mountForm({
      ...emptyStackGit(),
      repo_url: 'https://git.example.com/a.git',
      auth: 'token',
    });
    const next = wrapper.findAll('button').find((b) => b.text() === 'Next')!;
    expect(next.attributes('disabled')).toBeDefined();
  });
});
