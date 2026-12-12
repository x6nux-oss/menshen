import { useQueryClient } from '@tanstack/react-query'
import { Merge, RefreshCw, Search, Square } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { miniQueryKeys, useRuleAgent } from '../api/hooks'
import { useRulesMutation } from '../api/mutations'
import type { RuleAgent, RuleAgentStartResp } from '../api/types'
import { fmtTS } from '../lib/format'
import { useToast } from './feedback'
import { Badge, Button, Spinner } from './ui'

function agentStatus(agent: RuleAgent | undefined, failed: boolean) {
  if (failed || agent?.error) return <Badge tone="no">失败</Badge>
  if (agent?.running) return <Badge tone="warn">运行中</Badge>
  if (agent?.result || agent?.finished_at) return <Badge tone="ok">已完成</Badge>
  return <Badge tone="neutral">空闲</Badge>
}

function agentMessage(agent: RuleAgent | undefined) {
  if (!agent?.running) {
    return '每轮最多发现 3 条规则。去重后只有 1～2 条文案时，仅精确匹配整条原文。审查只改动已托管的 AI 规则。'
  }
  const task = agent.review
    ? '正在审查与合并规则'
    : agent.target_log_id > 0
      ? `正在针对记录 #${agent.target_log_id} 总结必封规则`
      : '正在从历史封禁里总结必封规则'
  return `${task}…已执行 ${agent.steps_count} 步${agent.started_at ? ` · 开始于 ${fmtTS(agent.started_at)}` : ''}`
}

export function RuleAgentPanel() {
  const client = useQueryClient()
  const toast = useToast()
  const status = useRuleAgent()
  const agent = status.data?.agent
  const start = useRulesMutation<RuleAgentStartResp>()
  const stop = useRulesMutation<{ stopped: boolean }>()
  const running = agent?.running ?? false
  const wasRunning = useRef(false)

  useEffect(() => {
    if (wasRunning.current && agent && !agent.running) {
      void client.invalidateQueries({ queryKey: miniQueryKeys.rules })
    }
    wasRunning.current = agent?.running ?? false
  }, [agent, client])

  function launch(action: 'agent_start' | 'agent_review') {
    start.mutate({ action }, {
      onSuccess: async (response) => {
        await client.cancelQueries({ queryKey: miniQueryKeys.rulesAgent })
        wasRunning.current = true
        client.setQueryData(miniQueryKeys.rulesAgent, { agent: response.agent })
        await client.invalidateQueries({ queryKey: miniQueryKeys.rulesAgent })
        toast(action === 'agent_review' ? '已启动审查与合并' : '已开始规则发现')
      },
      onError: (error) => toast(error.message),
    })
  }

  function requestStop() {
    stop.mutate({ action: 'agent_stop' }, {
      onSuccess: (response) => toast(response.stopped ? '已请求停止，当前步骤结束后收尾' : '当前没有运行中的任务'),
      onError: (error) => toast(error.message),
    })
  }

  const pending = start.isPending || stop.isPending
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 flex-[1_1_20rem] items-center gap-2 text-[13px] leading-normal text-muted-foreground" role="status">
          {agentStatus(agent, status.isError)}
          {status.isError ? (
            <>
              <p className="text-destructive">状态读取失败</p>
              <Button size="sm" variant="ghost" onClick={() => void status.refetch()}>
                <RefreshCw aria-hidden /> 重试
              </Button>
            </>
          ) : <p>{agentMessage(agent)}</p>}
        </div>
        <div className="flex flex-wrap gap-2">
          {running ? (
            <Button size="sm" variant="outline" className="text-destructive" disabled={pending} onClick={requestStop}>
              {stop.isPending ? <Spinner size={14} /> : <Square aria-hidden />} 停止
            </Button>
          ) : (
            <>
              <Button size="sm" disabled={pending} onClick={() => launch('agent_start')}>
                {start.isPending && start.variables?.action === 'agent_start' ? <Spinner size={14} /> : <Search aria-hidden />}
                开始发现
              </Button>
              <Button size="sm" variant="outline" disabled={pending} onClick={() => launch('agent_review')}>
                {start.isPending && start.variables?.action === 'agent_review' ? <Spinner size={14} /> : <Merge aria-hidden />}
                审查与合并
              </Button>
            </>
          )}
        </div>
      </div>
      {!running && agent && (agent.error || agent.result || agent.created_rule_ids?.length > 0) && (
        <div className="mt-3 border-t border-border pt-3 text-[13px] leading-relaxed break-words whitespace-pre-wrap">
          {agent.error && <p className="text-destructive">失败：{agent.error}</p>}
          {agent.result && <p>{agent.result}</p>}
          {agent.created_rule_ids?.length > 0 && (
            <p className="mt-1 text-muted-foreground">
              本轮创建规则：{agent.created_rule_ids.map((id) => `#${id}`).join('、')}，可在下方列表查看与测试
            </p>
          )}
        </div>
      )}
    </>
  )
}
