import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'

import RunInspector from './RunInspector.vue'
import type { RunInspection } from '../types/chat'

function sampleInspection(): RunInspection {
  return {
    trace_id: 'trc_1234567890',
    session_id: 'sess_1',
    status: 'degraded',
    turn_type: 'agent_reading',
    total_ms: 1250,
    summary: {
      primary_domain: 'bazi',
      task_intent: 'direct_bazi',
      decision_source: 'supervisor',
      inspection_text: '八字合同发生修复或恢复策略介入。',
    },
    diagnostics: [
      {
        severity: 'warn',
        stage: 'agent',
        code: 'contract.repaired',
        title: '八字合同发生修复或恢复策略介入。',
        evidence: ['bazi.final.audit_result=repaired'],
        next_action: '查看八字内部 graph path。',
        span_id: 'spn_child',
      },
    ],
    spans: [
      {
        span_id: 'root',
        name: 'chat.turn',
        label: 'chat.turn',
        kind: 'AGENT',
        category: 'agent',
        status: 'ok',
        duration_ms: 1250,
        attributes: {
          primary_domain: 'bazi',
          task_intent: 'direct_bazi',
        },
      },
      {
        span_id: 'spn_child',
        parent_span_id: 'root',
        name: 'contract_gate',
        label: '结果验收',
        kind: 'CHAIN',
        category: 'guard',
        status: 'degraded',
        duration_ms: 30,
        attributes: {
          'bazi.final.audit_result': 'repaired',
          'bazi.contract.recovery_policy': 'dynamic_facts_only',
        },
      },
    ],
  }
}

describe('RunInspector', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('renders triage, span tree, and selected span detail', async () => {
    const wrapper = mount(RunInspector, {
      props: {
        inspection: sampleInspection(),
        transport: {
          doneReceived: true,
          componentTypesReceived: ['run-inspection'],
          parseWarnings: [],
        },
      },
    })

    expect(wrapper.text()).toContain('Run Inspector')
    expect(wrapper.text()).toContain('Agent Chain')
    expect(wrapper.text()).toContain('合同/护栏')
    expect(wrapper.text()).toContain('八字合同发生修复或恢复策略介入')
    expect(wrapper.text()).toContain('八字合同')
    expect(wrapper.text()).toContain('bazi.final.audit_result=repaired')
    expect(wrapper.text()).toContain('结果验收')
  })

  it('shows transport warnings without backend inspection', () => {
    const wrapper = mount(RunInspector, {
      props: {
        inspection: null,
        isLoading: false,
        transport: {
          doneReceived: false,
          componentTypesReceived: [],
          parseWarnings: ['无法解析 SSE component 数据：{bad json}'],
        },
      },
    })

    expect(wrapper.text()).toContain('无法解析 SSE component 数据')
    expect(wrapper.text()).toContain('前端未收到 done 事件')
  })

  it('loads raw trace lazily and redacts sensitive fields by default', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        trace_id: 'trc_1234567890',
        user_message: '完整用户输入',
        attributes: {
          'input.value': '原始输入',
          'output.value': '模型完整输出',
          model: 'deepseek-v4-flash',
        },
        spans: [],
      }),
    })
    vi.stubGlobal('fetch', fetchMock)

    const wrapper = mount(RunInspector, {
      props: {
        inspection: sampleInspection(),
        transport: {
          doneReceived: true,
          componentTypesReceived: ['run-inspection'],
          parseWarnings: [],
        },
      },
    })

    await wrapper.findAll('button').find((button) => button.text().includes('加载全量 Trace'))!.trigger('click')
    await flushPromises()

    expect(fetchMock).toHaveBeenCalledWith('/api/debug/traces/trc_1234567890')
    expect(wrapper.text()).toContain('Raw Trace')
    expect(wrapper.text()).toContain('model')
    expect(wrapper.text()).toContain('[已折叠')
    expect(wrapper.text()).not.toContain('完整用户输入')

    await wrapper.find('input[type="checkbox"]').setValue(true)
    expect(wrapper.text()).toContain('完整用户输入')
  })
  it('distinguishes a completed request from an undelivered task and copies its diagnosis', async () => {
    const inspection = sampleInspection()
    inspection.status = 'ok'
    const failure = { dispatch: 2, stage: 'review', result: 'failed', code: 'missing', duration_ms: 3 }
    inspection.delivery = { outcome: 'undelivered', intent: 'fortune_followup',
      previous_question: { question: '整体吧', timestamp: '2026-12-07', trace_id: 'trc_previous' },
      tasks: [{ id: 'task-1', part_id: 'part-1', kind: 'reading', question: '整体解读', owner_id: 'profile-v2', state: 'failed', recovered: false, first_failure: failure, final_block: failure }] }
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
    const wrapper = mount(RunInspector, { props: { inspection, transport: null } })
    expect(wrapper.text()).toContain('请求 ok')
    expect(wrapper.text()).toContain('交付 未交付')
    expect(wrapper.text()).toContain('trc_previous')
    expect(wrapper.text()).toContain('profile-v2')
    expect(wrapper.text()).toContain('最终阻塞 派发 2 / review / missing')
    await wrapper.findAll('button').find(b => b.text() === '复制诊断 JSON')!.trigger('click')
    expect(JSON.parse(writeText.mock.calls[0][0]).delivery).toEqual(inspection.delivery)
  })

  it('labels a legacy trace without delivery evidence', () => {
    const wrapper = mount(RunInspector, { props: { inspection: sampleInspection(), transport: null } })
    expect(wrapper.text()).toContain('交付 未记录')
  })

})
