<script setup lang="ts">
import { computed, onMounted, ref, useId, watch } from 'vue';

import {
  listGitCredentials,
  scanStackGit,
  testStackGit,
  type GitCredential,
  type GitScan,
  type StackGitInput,
} from '../api/client';

// StackGitForm edits where a stack's compose file comes from. The token or key is one of
// the user's saved credentials, or a new one, which is saved to their account. A secret
// left empty keeps the stored one ("stored"), which the server only allows while it would
// go to the same place.
//
// It has two steps: the repository and how to log in (with Test), then the ref and files,
// offered from a scan of the repository. step is 2 once the files can be picked.
const input = defineModel<StackGitInput>({ required: true });
const step = defineModel<1 | 2>('step', { default: 1 });
const props = defineProps<{ disabled?: boolean; hasSecret?: boolean; env: string; stack?: string }>();

const pollMinutes = computed({
  get: () => (input.value.poll_seconds ? String(input.value.poll_seconds / 60) : ''),
  set: (v: string) => (input.value = { ...input.value, poll_seconds: Math.round(Number(v) * 60) || 0 }),
});

const credentials = ref<GitCredential[]>([]);
// mine are the saved credentials for the chosen way to log in.
const mine = computed(() => credentials.value.filter((c) => c.auth === input.value.auth));
// stored is the credential the stack has, kept as it is.
const storedID = input.value.credential_id ?? 0;
const storedAuth = input.value.auth;
const showStored = computed(() => !!props.hasSecret && input.value.auth === storedAuth);
const choice = ref<'stored' | 'new' | number>(props.hasSecret ? 'stored' : 'new');

function initialChoice(): 'stored' | 'new' | number {
  if (showStored.value) return mine.value.some((c) => c.id === storedID) ? storedID : 'stored';
  return mine.value[0]?.id ?? 'new';
}

onMounted(async () => {
  try {
    credentials.value = await listGitCredentials();
  } catch {
    credentials.value = []; // Entering a new one still works.
  }
  choice.value = initialChoice();
});

watch(
  () => input.value.auth,
  () => (choice.value = initialChoice()),
);

watch(choice, (c) => {
  if (c === 'new') {
    input.value = { ...input.value, credential_id: 0 };
  } else if (c === 'stored') {
    input.value = { ...input.value, credential_id: storedID, secret: '' };
  } else {
    const cred = credentials.value.find((x) => x.id === c);
    input.value = {
      ...input.value,
      credential_id: c,
      secret: '',
      username: cred?.username ?? input.value.username,
    };
  }
});

const testing = ref(false);
const testResult = ref<{ ok: boolean; text: string } | null>(null);
watch(
  input,
  () => {
    testResult.value = null;
  },
  { deep: true },
);

// canNext: a public repository needs no test; one with a login must pass it first.
const canNext = computed(
  () => !!input.value.repo_url && (input.value.auth === 'none' || !!testResult.value?.ok),
);

const scan = ref<GitScan | null>(null);
const scanning = ref(false);
const scanError = ref('');
const ids = useId();
const refOptions = computed(() => [...(scan.value?.branches ?? []), ...(scan.value?.tags ?? [])]);

// runScan lists the refs and the files at the head of input.ref. Only the default branch
// is filled in, and only when no ref is set; the files are left to pick.
async function runScan() {
  scanning.value = true;
  scanError.value = '';
  try {
    const res = await scanStackGit(props.env, input.value, props.stack);
    scan.value = res;
    if (!input.value.ref && res.default_branch) input.value = { ...input.value, ref: res.default_branch };
  } catch (e) {
    scanError.value = e instanceof Error ? e.message : String(e);
  } finally {
    scanning.value = false;
  }
}

async function onNext() {
  step.value = 2;
  await runScan();
}

function onBack() {
  step.value = 1;
  scan.value = null;
  scanError.value = '';
}

async function onTest() {
  testing.value = true;
  testResult.value = null;
  try {
    const { commit } = await testStackGit(props.env, input.value, props.stack);
    testResult.value = { ok: true, text: `OK: the ref is at ${commit.slice(0, 12)}` };
  } catch (e) {
    testResult.value = { ok: false, text: e instanceof Error ? e.message : String(e) };
  } finally {
    testing.value = false;
  }
}
</script>

<template>
  <div class="git-form">
    <template v-if="step === 1">
      <label class="field">
        <span>Repository URL</span>
        <input
          v-model.trim="input.repo_url"
          required
          maxlength="2048"
          autocapitalize="off"
          spellcheck="false"
          placeholder="https://git.example.com/me/app.git"
          :disabled="disabled"
        />
      </label>
      <div class="row">
        <label class="field">
          <span>Log in with</span>
          <select v-model="input.auth" :disabled="disabled">
            <option value="none">Nothing (public repository)</option>
            <option value="token">Token over HTTPS</option>
            <option value="ssh">SSH key</option>
          </select>
        </label>
        <label v-if="input.auth !== 'none' && choice === 'new'" class="field">
          <span>Username <span class="muted">(default git)</span></span>
          <input v-model.trim="input.username" maxlength="255" spellcheck="false" :disabled="disabled" />
        </label>
      </div>
      <label v-if="input.auth !== 'none'" class="field">
        <span>{{ input.auth === 'ssh' ? 'SSH key' : 'Token' }}</span>
        <select v-model="choice" :disabled="disabled">
          <option v-if="showStored" value="stored">The stored one</option>
          <option v-for="c in mine" :key="c.id" :value="c.id">
            {{ c.name }} ({{ c.username || 'git' }})
          </option>
          <option value="new">Enter a new one</option>
        </select>
      </label>
      <div v-if="input.auth !== 'none' && choice === 'new'" class="row">
        <label v-if="input.auth === 'token'" class="field">
          <span>New token</span>
          <input v-model="input.secret" type="password" autocomplete="off" required :disabled="disabled" />
        </label>
        <label class="field">
          <span>Save as <span class="muted">(empty: host and username)</span></span>
          <input
            v-model.trim="input.credential_name"
            maxlength="255"
            spellcheck="false"
            :disabled="disabled"
          />
        </label>
      </div>
      <template v-if="input.auth === 'ssh'">
        <label v-if="choice === 'new'" class="field">
          <span>New private key <span class="muted">(PEM, without a passphrase)</span></span>
          <textarea
            v-model="input.secret"
            rows="4"
            class="mono"
            autocomplete="off"
            spellcheck="false"
            required
            :disabled="disabled"
          />
        </label>
        <label class="field">
          <span>known_hosts <span class="muted">(the output of ssh-keyscan for the git server)</span></span>
          <textarea
            v-model="input.known_hosts"
            rows="2"
            class="mono"
            required
            spellcheck="false"
            :disabled="disabled"
          />
        </label>
      </template>
      <p v-if="input.auth !== 'none'" class="muted">
        A new token or key is saved to your account, encrypted, and never shown again; only you can pick it.
      </p>
      <div class="test">
        <button type="button" :disabled="disabled || testing || !input.repo_url" @click="onTest">
          {{ testing ? 'Testing…' : 'Test' }}
        </button>
        <button type="button" class="primary" :disabled="disabled || !canNext" @click="onNext">Next</button>
        <span v-if="testResult" :class="testResult.ok ? 'ok' : 'error'" role="status">{{
          testResult.text
        }}</span>
      </div>
    </template>
    <template v-else>
      <div class="test">
        <button type="button" :disabled="disabled || scanning" @click="onBack">Back</button>
        <span class="muted mono">{{ input.repo_url }}</span>
        <span v-if="scanning" class="muted" role="status">Reading the repository…</span>
        <span v-else-if="scanError" class="error" role="alert">{{ scanError }}</span>
        <span v-else-if="scan?.truncated" class="muted">Only the first 1000 of each are listed.</span>
      </div>
      <div class="row">
        <label class="field">
          <span>Branch or tag <span class="muted">(empty: the default branch)</span></span>
          <input
            v-model.trim="input.ref"
            :list="`${ids}-refs`"
            maxlength="255"
            spellcheck="false"
            :disabled="disabled || scanning"
            @change="runScan"
          />
        </label>
        <label class="field">
          <span>Compose file</span>
          <input
            v-model.trim="input.compose_path"
            :list="`${ids}-compose`"
            required
            maxlength="1024"
            spellcheck="false"
            :disabled="disabled"
          />
        </label>
        <label class="field">
          <span>Env file <span class="muted">(optional)</span></span>
          <input
            v-model.trim="input.env_path"
            :list="`${ids}-env`"
            maxlength="1024"
            spellcheck="false"
            :disabled="disabled"
          />
        </label>
        <label class="field">
          <span>Env example <span class="muted">(optional)</span></span>
          <input
            v-model.trim="input.env_example_path"
            :list="`${ids}-env`"
            maxlength="1024"
            spellcheck="false"
            :disabled="disabled"
          />
        </label>
        <label class="field">
          <span>Check every <span class="muted">(minutes; empty: never)</span></span>
          <input v-model="pollMinutes" type="number" min="1" max="1440" step="1" :disabled="disabled" />
        </label>
      </div>
      <datalist :id="`${ids}-refs`">
        <option v-for="r in refOptions" :key="r" :value="r" />
      </datalist>
      <datalist :id="`${ids}-compose`">
        <option v-for="f in scan?.compose_files ?? []" :key="f" :value="f" />
      </datalist>
      <datalist :id="`${ids}-env`">
        <option v-for="f in scan?.env_files ?? []" :key="f" :value="f" />
      </datalist>
      <p v-if="input.env_path" class="muted">
        At every pull it fills the stack's .env with the variables the .env lacks or has empty. Values set in
        the .env, such as secrets, always win; empty values in the file are ignored.
      </p>
      <p class="muted">
        An env example only gives hints in the .env form editor (its comments, and its values as
        placeholders); a pull never sets anything from it. Left empty, a .env.example next to the compose file
        is used, if there is one.
      </p>
    </template>
  </div>
</template>

<style scoped>
.git-form {
  display: grid;
  gap: 0.75rem;
}

.field {
  display: grid;
  gap: 0.3rem;
  align-content: start;
}

.row {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr));
  gap: 0.75rem;
}

.mono {
  font-family: var(--mono);
  font-size: 0.85rem;
}

p {
  margin: 0;
}

.test {
  display: flex;
  gap: 0.75rem;
  align-items: center;
  flex-wrap: wrap;
}

.ok {
  color: var(--ok-text);
}
</style>
