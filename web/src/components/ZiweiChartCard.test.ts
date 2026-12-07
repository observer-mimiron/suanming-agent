import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'

import ZiweiChartCard from './ZiweiChartCard.vue'

it('区分亮度不与化权，并在复制盘面时保留两项', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  const wrapper = mount(ZiweiChartCard, {
    props: {
      data: {
        palaces: [{
          name: '夫妻宫',
          is_body_palace: true,
          major_stars: [
            { name: '太阳', brightness: '得' },
            { name: '太阴', brightness: '不', mutagen: '化权' },
            { name: '天机', brightness: '旺', mutagen: '化科' },
          ],
        }],
      },
    },
  })

  expect(wrapper.get('.zw-main-stars').text()).toContain('太阴亮度不权')
  expect(wrapper.get('.zw-main-stars').text()).toContain('天机旺科')
  await wrapper.get('.zw-copy-btn').trigger('click')
  const markdown = writeText.mock.calls[0][0] as string
  expect(markdown).toContain('太阴（亮度不，化权）')
  expect(markdown).toContain('太阳（得）')
  expect(markdown).toContain('天机（旺，化科）')
})
