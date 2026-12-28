// 判定记录详情：完整正文与理由，人工处置按钮（AI 复查 / 解封 / 加白 / 标记 / 联封）。
import { useLog, useMiniState } from '../../api/hooks'
import { useLogactMutation, useRulesMutation } from '../../api/mutations'
import { actionLabel, deciderLabel, displayTz, fmtTSFull, kindLabel, verdictLabel } from '../../lib/format'
import { verdictInfo } from '../../lib/status'
import { openLink } from '../../telegram'
import { Button } from '../../components/ui'
import { ChatRef } from '../../components/mobile'
import { CardBlock, ConfirmButton, InfoList, PageHeader, StatusBadge } from '../components'
import { useRunFeedback } from '../feedback'
import { useAdminNav } from '../nav'
import { ApiError } from '../../api/client'

export function LogDetailView({ id }: { id: number }) {
  const log = useLog(id)
  const state = useMiniState(true)
  const run = useRunFeedback()
  const nav = useAdminNav()
  const actMut = useLogactMutation()
  const rulesMut = useRulesMutation<{ ok: boolean }>()

  if (log.isPending) return <span className="text-sm text-muted-foreground">加载中…</span>
  if (log.isError) {
    const status = log.error instanceof ApiError ? log.error.status : 0
    return (
      <CardBlock>
        <span className="text-sm text-muted-foreground">
          {status === 404 ? '记录不存在。' : '记录加载失败，请稍后重试。'}
        </span>
      </CardBlock>
    )
  }

  const row = log.data
  const tz = state.data ? displayTz(state.data) : undefined
  const main = state.data?.me.main ?? false
  const chat = state.data?.chats.find((c) => c.chat_id === row.chat_id && c.bot_id === row.bot_id)

  const act = (action: string, okText: string) => run(actMut.mutateAsync({ id, action }), okText)

  return (
    <>
      <PageHeader
        title={`记录 #${row.id}`}
        subtitle={fmtTSFull(row.created_at, tz)}
        actions={<StatusBadge info={verdictInfo(row.verdict)} />}
      />

      <CardBlock title="判定">
        <InfoList
          items={[
            { label: '结论', value: verdictLabel(row.verdict) },
            { label: '置信度', value: row.confidence },
            { label: '判定方', value: deciderLabel(row.decider) },
            { label: '类型', value: kindLabel(row.kind) },
            { label: '处置', value: actionLabel(row.action) },
            { label: '开销', value: row.cost_text || '—' },
            { label: '用户', value: `uid ${row.user_id}` },
            {
              label: '群组',
              value: (
                <ChatRef name={row.chat || chat?.title} url={row.chat_url} fallback={row.chat_id} />
              ),
            },
          ]}
        />
      </CardBlock>

      <CardBlock
        title="处置"
        actions={
          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="outline" disabled={actMut.isPending} onClick={() => act('review', '已发起 AI 复查')}>
              AI 复查
            </Button>
            {row.verdict === 'ad' && row.action !== 'undone' && (
              <ConfirmButton
                size="small"
                variant="outlined"
                title="标记为非广告"
                description="撤销这条广告判定与相应限制，并把它作为非广告反例；相同内容之后不再直接按广告删除。"
                confirmLabel="标记"
                disabled={actMut.isPending}
                onConfirm={() => act('undo', '已标记为非广告')}
              >
                标记为非广告
              </ConfirmButton>
            )}
            <Button size="sm" variant="outline" disabled={actMut.isPending} onClick={() => act('unmute', '已解除限制')}>
              解封
            </Button>
            <Button size="sm" variant="outline" disabled={actMut.isPending} onClick={() => act('white', '已加入白名单')}>
              加白名单 24h
            </Button>
            <ConfirmButton
              size="small"
              variant="outlined"
              danger
              title="人工标记为广告"
              description="不经 AI，按最高档处置（删除 + 禁言/封禁）并进联合封禁名单。"
              confirmLabel="标记"
              disabled={actMut.isPending}
              onConfirm={() => act('ban', '已标记')}
            >
              人工标记广告
            </ConfirmButton>
            {main && (
              <>
                <ConfirmButton
                  size="small"
                  variant="outlined"
                  danger
                  title="加入全局联合封禁"
                  description="该用户将在所有使用本服务的群组被拦截。"
                  confirmLabel="联封"
                  disabled={actMut.isPending}
                  onConfirm={() => act('gban', '已加入联合封禁')}
                >
                  加入联封
                </ConfirmButton>
                <ConfirmButton
                  size="small"
                  variant="outlined"
                  title="解除联合封禁"
                  description="撤销全局与专属联合封禁名单中的这个人。"
                  confirmLabel="解除"
                  disabled={actMut.isPending}
                  onConfirm={() => act('ungban', '已解除联封')}
                >
                  解除联封
                </ConfirmButton>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={rulesMut.isPending}
                  onClick={() => run(rulesMut.mutateAsync({ action: 'agent_start', record_id: id }), '已启动规则发现')}
                >
                  AI 写规则
                </Button>
              </>
            )}
          </div>
        }
      >
        <p className="text-[12.5px] leading-relaxed text-muted-foreground">
          处置会立即作用到群组。「标记为非广告」撤销判定并解除限制；解封与加白对之后 24 小时内的发言生效；「AI 写规则」围绕本条原文提炼正则。
        </p>
      </CardBlock>

      <CardBlock
        title="正文"
        actions={
          row.view_url ? (
            <Button size="sm" variant="ghost" onClick={() => openLink(row.view_url)}>
              查看原文
            </Button>
          ) : undefined
        }
      >
        <p className="text-[13.5px] leading-relaxed whitespace-pre-wrap">
          {row.text || '（无正文留底）'}
        </p>
      </CardBlock>

      <CardBlock title="理由">
        <p className="text-[13.5px] leading-relaxed whitespace-pre-wrap">{row.reason || '—'}</p>
      </CardBlock>

      <div>
        <Button size="sm" variant="ghost" onClick={() => nav.go({ k: 'user', id: row.user_id })}>
          查看该用户资料 →
        </Button>
      </div>
    </>
  )
}
