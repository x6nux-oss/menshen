// 桌面端管理面板的外壳测试：会话有效时渲染侧栏与内容，401 时给登录指引。
// api 替换为 spy，其余（ApiError）保真。
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, api } from '../api/client'
import { mockLogs, mockRuleAgent, mockRules, mockRuleTest, mockState } from '../mocks/fixtures'
import { AdminApp } from './AdminApp'

vi.mock('../api/client', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../api/client')>()
  return { ...mod, api: vi.fn() }
})

const mockApi = vi.mocked(api)

function mockSystemTheme(initial: 'light' | 'dark') {
  let dark = initial === 'dark'
  const listeners = new Set<(event: MediaQueryListEvent) => void>()
  const media = {
    get matches() {
      return dark
    },
    media: '(prefers-color-scheme: dark)',
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: (_event: string, listener: (event: MediaQueryListEvent) => void) => {
      listeners.add(listener)
    },
    removeEventListener: (_event: string, listener: (event: MediaQueryListEvent) => void) => {
      listeners.delete(listener)
    },
    dispatchEvent: () => false,
  }
  vi.stubGlobal('matchMedia', () => media)
  return {
    set(next: 'light' | 'dark') {
      dark = next === 'dark'
      for (const listener of listeners) {
        listener({ matches: dark, media: media.media } as MediaQueryListEvent)
      }
    },
  }
}

function mockApiByOp() {
  mockApi.mockImplementation((async (op: string) => {
    if (op === 'state') return mockState
    if (op === 'logs') return { logs: mockLogs, page: 1, total: mockLogs.length }
    return { ok: true }
  }) as never)
}

beforeEach(() => {
  mockApi.mockReset()
  window.history.replaceState(null, '', '/admin/?bot=42')
})

afterEach(() => {
  localStorage.clear()
  document.documentElement.classList.remove('dark')
  vi.unstubAllGlobals()
})

describe('AdminApp', () => {
  it('会话有效：侧栏列出入口，内容区渲染概览', async () => {
    mockApiByOp()
    render(<AdminApp />)

    expect(await screen.findByText('🛡 门神')).toBeInTheDocument()
    expect(screen.getAllByText('机器人').length).toBeGreaterThan(0)
    expect(screen.getAllByText('群组').length).toBeGreaterThan(0)
    expect(screen.getAllByText('记录').length).toBeGreaterThan(0)
    expect(screen.getByText('退出登录')).toBeInTheDocument()
    // 概览的指标卡。
    expect((await screen.findAllByText('近 24 小时')).length).toBeGreaterThan(0)
  })

  it('会话过期（state 401）：显示获取登录链接的指引', async () => {
    mockApi.mockImplementation((async (op: string) => {
      if (op === 'state') throw new ApiError(401, '网页版登录已过期')
      return { ok: true }
    }) as never)
    render(<AdminApp />)

    expect(await screen.findByText('需要登录')).toBeInTheDocument()
    expect(screen.getByText(/🖥 网页版（浏览器打开）/)).toBeInTheDocument()
  })

  it('入口缺少机器人参数（state 400）：提示重新获取链接，不误报网络异常', async () => {
    window.history.replaceState(null, '', '/admin/')
    mockApi.mockRejectedValue(new ApiError(400, '未知的 bot'))
    render(<AdminApp />)

    expect(await screen.findByRole('heading', { name: '机器人参数缺失或无效' })).toBeInTheDocument()
    expect(screen.getByText(/请在 Telegram 里打开/)).toBeInTheDocument()
    expect(screen.queryByText('网络异常')).not.toBeInTheDocument()
  })

  it('规则详情：开关成功不渲染测试结果，重新测试后才展示', async () => {
    window.history.replaceState(null, '', '/admin/rules/1?bot=42')
    let rule = mockRules[0]
    mockApi.mockImplementation((async (op: string, body: { action: string }) => {
      if (op === 'state') return mockState
      if (body.action === 'list') return { rules: [rule] }
      if (body.action === 'test') return { test: mockRuleTest }
      if (body.action === 'toggle') rule = { ...rule, enabled: false }
      return { ok: true }
    }) as never)
    render(<AdminApp />)

    fireEvent.click(await screen.findByRole('switch', { name: '启用规则' }))
    await waitFor(() => expect(screen.getByRole('switch', { name: '启用规则' })).not.toBeChecked())
    expect(screen.queryByText('FP（误封）')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '重新跑全库测试' }))
    expect(await screen.findByText('FP（误封）')).toBeInTheDocument()
  })

  it('上游详情：仅连通性测试成功才显示连通正常', async () => {
    window.history.replaceState(null, '', '/admin/upstreams/1?bot=42')
    mockApiByOp()
    render(<AdminApp />)

    fireEvent.click(await screen.findByRole('switch', { name: '启用该上游' }))
    await screen.findByText('已停用')
    expect(screen.queryByText('连通正常')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '测试' }))
    expect(await screen.findByText('连通正常')).toBeInTheDocument()
  })

  it('规则发现：启动后同步运行态，结束时刷新新规则', async () => {
    window.history.replaceState(null, '', '/admin/rules?bot=42')
    let agent = mockRuleAgent
    mockApi.mockImplementation((async (op: string, body: { action: string }) => {
      if (op === 'state') return mockState
      if (body.action === 'list') return { rules: agent.result ? mockRules : [] }
      if (body.action === 'agent_start') agent = { ...agent, running: true }
      return { ok: true, agent }
    }) as never)
    render(<AdminApp />)

    await screen.findByText(/未在运行/)
    fireEvent.click(screen.getByRole('button', { name: '开始发现' }))
    expect(await screen.findByRole('button', { name: '停止' })).toBeInTheDocument()
    agent = { ...agent, running: false, result: '发现完成' }
    expect(await screen.findByText(mockRules[0].name, undefined, { timeout: 6000 })).toBeInTheDocument()
  }, 15000)

  it('正则测试：输入变更后忽略旧结果，保留当前输入的错误提示', async () => {
    window.history.replaceState(null, '', '/admin/rules?bot=42')
    let release!: () => void
    const pending = new Promise<void>((resolve) => { release = resolve })
    mockApi.mockImplementation((async (op: string, body: { action: string; pattern: string }) => {
      if (op === 'state') return mockState
      if (body.action === 'list') return { rules: [] }
      if (body.action === 'agent_status') return { agent: mockRuleAgent }
      if (body.pattern === '[') throw new ApiError(400, '缺少右括号')
      await pending
      return { test: mockRuleTest }
    }) as never)
    render(<AdminApp />)

    fireEvent.click(await screen.findByRole('button', { name: '测试正则' }))
    const input = await screen.findByLabelText('正则')
    const submit = screen.getByRole('button', { name: '测试' })
    fireEvent.change(input, { target: { value: '兼职' } })
    fireEvent.click(submit)
    await waitFor(() => expect(submit).toBeDisabled())
    fireEvent.change(input, { target: { value: '[' } })
    release()
    await waitFor(() => expect(submit).toBeEnabled())
    expect(screen.queryByText('FP（误封）')).not.toBeInTheDocument()
    fireEvent.click(submit)
    expect(await screen.findByRole('alert')).toHaveTextContent('缺少右括号')
    expect(input).toHaveValue('[')
  })

  it('系统主题变化不覆盖用户显式选择', async () => {
    const system = mockSystemTheme('light')
    localStorage.setItem('menshen-theme', 'dark')
    mockApiByOp()
    render(<AdminApp />)

    await screen.findByText('🛡 门神')
    expect(document.documentElement.classList.contains('dark')).toBe(true)

    act(() => system.set('light'))
    expect(document.documentElement.classList.contains('dark')).toBe(true)
  })

  it('回到跟随系统后与当前系统主题保持一致', async () => {
    const system = mockSystemTheme('dark')
    mockApiByOp()
    render(<AdminApp />)

    await screen.findByText('🛡 门神')
    const toggle = screen.getByRole('button', { name: '主题：跟随系统' })
    fireEvent.click(toggle)
    fireEvent.click(toggle)
    expect(localStorage.getItem('menshen-theme')).toBe('dark')

    fireEvent.click(toggle)
    expect(localStorage.getItem('menshen-theme')).toBeNull()
    expect(document.documentElement.classList.contains('dark')).toBe(true)

    act(() => system.set('light'))
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })
})
