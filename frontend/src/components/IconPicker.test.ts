import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import IconPicker from './IconPicker.vue';

const mountPicker = (props: Record<string, unknown> = {}) => {
  const upload = vi.fn().mockResolvedValue({ icon: 'abc' });
  const remove = vi.fn().mockResolvedValue(undefined);
  const w = mount(IconPicker, {
    props: { kind: 'stack', src: '', editable: true, upload, remove, ...props },
  });
  return { w, upload, remove };
};

const choose = async (w: ReturnType<typeof mountPicker>['w'], file: File) => {
  const input = w.find('input[type="file"]');
  Object.defineProperty(input.element, 'files', { value: [file], configurable: true });
  await input.trigger('change');
  await flushPromises();
};

describe('IconPicker', () => {
  it('uploads a chosen PNG or SVG and reports the new hash', async () => {
    const { w, upload } = mountPicker();
    const file = new File(['<svg/>'], 'logo.svg', { type: 'image/svg+xml' });
    await choose(w, file);
    expect(upload).toHaveBeenCalledWith(file);
    expect(w.emitted('changed')).toEqual([['abc']]);
  });

  it('refuses other files and big ones before sending them', async () => {
    const { w, upload } = mountPicker();
    await choose(w, new File(['x'], 'logo.jpg', { type: 'image/jpeg' }));
    expect(w.find('[role="alert"]').text()).toContain('PNG or an SVG');
    await choose(w, new File([new Uint8Array(256 * 1024 + 1)], 'big.png', { type: 'image/png' }));
    expect(w.find('[role="alert"]').text()).toContain('256 KiB');
    expect(upload).not.toHaveBeenCalled();
  });

  it('shows why an upload failed', async () => {
    const { w } = mountPicker({
      upload: vi.fn().mockRejectedValue(new Error('the SVG may not contain <script>')),
    });
    await choose(w, new File(['<svg/>'], 'x.svg', { type: 'image/svg+xml' }));
    expect(w.find('[role="alert"]').text()).toBe('the SVG may not contain <script>');
    expect(w.emitted('changed')).toBeUndefined();
  });

  it('resets a custom icon to the default', async () => {
    const { w, remove } = mountPicker({ src: '/icon?v=1' });
    await w.find('button.reset').trigger('click');
    await flushPromises();
    expect(remove).toHaveBeenCalled();
    expect(w.emitted('changed')).toEqual([['']]);
  });

  it('only shows the icon without editable', () => {
    const { w } = mountPicker({ editable: false, src: '/icon?v=1' });
    expect(w.find('button').exists()).toBe(false);
    expect(w.find('input').exists()).toBe(false);
    expect(w.find('img').exists()).toBe(true);
  });
});
