import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '../../api/client'
import { mockLogDetail, mockState } from '../../mocks/fixtures'
import { renderPage } from '../../test/renderPage'
import { AdminNavProvider } from '../nav'
import { LogDetailView } from './LogDetailView'

vi.mock('../../api/client', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../api/client')>()
  return { ...mod, api: vi.fn() }
})

const mockApi = vi.mocked(api)

beforeEach(() => {
  mockApi.mockReset()
  mockApi.mockImplementation((async (op: string) => {
    if (op === 'state') return mockState
    if (op === 'log') return mockLogDetail
    return { ok: true }
  }) as never)
})

describe('LogDetailView 人工处置', () => {
  it('标记为非广告确认后提交 logact undo', async () => {
    renderPage(
      <AdminNavProvider>
        <LogDetailView id={mockLogDetail.id} />
      </AdminNavProvider>,
    )
    await screen.findByRole('heading', { name: `记录 #${mockLogDetail.id}` })
    await userEvent.click(screen.getByRole('button', { name: '标记为非广告' }))
    await userEvent.click(await screen.findByRole('button', { name: '标记' }))
    await waitFor(() =>
      expect(
        mockApi.mock.calls.some(
          ([op, body]) =>
            op === 'logact' &&
            (body as Record<string, unknown>)?.id === mockLogDetail.id &&
            (body as Record<string, unknown>)?.action === 'undo',
        ),
      ).toBe(true),
    )
  })
})
