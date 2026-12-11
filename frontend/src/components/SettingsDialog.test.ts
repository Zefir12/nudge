import { mount } from '@vue/test-utils';
import { describe, expect, it } from 'vite-plus/test';

import SettingsDialog from './SettingsDialog.vue';

const mountDialog = (persistent?: boolean) =>
  mount(SettingsDialog, { props: { title: 'Edit', persistent }, slots: { default: '<input id="field" />' } });

describe('SettingsDialog', () => {
  it('closes on a backdrop click and Escape by default', async () => {
    const w = mountDialog();
    await w.find('dialog').trigger('click');
    expect(w.emitted('close')).toHaveLength(1);
    const cancel = new Event('cancel', { cancelable: true });
    w.find('dialog').element.dispatchEvent(cancel);
    expect(cancel.defaultPrevented).toBe(false);
  });

  it('ignores clicks inside the dialog', async () => {
    const w = mountDialog();
    await w.find('#field').trigger('click');
    expect(w.emitted('close')).toBeUndefined();
  });

  it('when persistent, ignores backdrop clicks', async () => {
    const w = mountDialog(true);
    await w.find('dialog').trigger('click');
    expect(w.emitted('close')).toBeUndefined();
  });

  it('when persistent, still lets Escape close it', () => {
    const w = mountDialog(true);
    const key = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
    w.find('dialog').element.dispatchEvent(key);
    const cancel = new Event('cancel', { cancelable: true });
    w.find('dialog').element.dispatchEvent(cancel);
    expect(key.defaultPrevented).toBe(false);
    expect(cancel.defaultPrevented).toBe(false);
  });

  it('when persistent, still closes through the close button', async () => {
    const w = mountDialog(true);
    await w.find('button.close').trigger('click');
    expect(w.emitted('close')).toHaveLength(1);
  });
});
