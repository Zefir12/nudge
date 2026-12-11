import { mount } from '@vue/test-utils';
import { describe, expect, it } from 'vitest';

import EntityIcon from './EntityIcon.vue';

describe('EntityIcon', () => {
  it('shows the icon set on it', () => {
    const w = mount(EntityIcon, { props: { kind: 'stack', src: '/api/v1/x/icon?v=1' } });
    expect(w.find('img').attributes('src')).toBe('/api/v1/x/icon?v=1');
    expect(w.find('svg').exists()).toBe(false);
  });

  it('shows the default for its kind without one', () => {
    const stack = mount(EntityIcon, { props: { kind: 'stack' } });
    const dep = mount(EntityIcon, { props: { kind: 'deployment', src: '' } });
    expect(stack.find('img').exists()).toBe(false);
    expect(stack.find('path').attributes('d')).not.toBe(dep.find('path').attributes('d'));
  });

  it('falls back to the default when the icon fails to load, until it changes', async () => {
    const w = mount(EntityIcon, { props: { kind: 'stack', src: '/a' } });
    await w.find('img').trigger('error');
    expect(w.find('img').exists()).toBe(false);
    await w.setProps({ src: '/b' });
    expect(w.find('img').attributes('src')).toBe('/b');
  });
});
