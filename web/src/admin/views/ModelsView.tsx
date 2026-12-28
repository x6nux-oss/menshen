// oxlint-disable react/set-state-in-effect -- 草稿态需要跟随服务端返回的值重置（保存后刷新）。
// 模型定价（主管理员）：列表 + 新增；详情页改价、启停、删除。
import { useEffect, useState } from "react";
import { Button, Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle, Input, Label, Select, SelectContent, SelectItem, SelectTrigger, SelectValue, Switch } from "../../components/ui";
import { useModelMutation } from "../../api/mutations";
import { useMiniState } from "../../api/hooks";
import { api } from "../../api/client";
import { filterRows } from "../../lib/filters";
import { SearchField } from "../../components/mobile";
import {
  CardBlock,
  ConfirmButton,
  DataTable,
  InfoList,
  PageHeader,
  StatusBadge,
  Toolbar,
} from "../components";
import type { Column } from "../components";
import { useRunFeedback } from "../feedback";
import { useAdminNav } from "../nav";
import { REASONING_EFFORTS } from "../../api/types";
import type { Model, Upstream, UpstreamModelsResp } from "../../api/types";
import { LocalModelsCard } from "../../components/mobile";

const REASONING_EFFORT_UNSET = "__unset__";

export function ModelsView() {
  const state = useMiniState(true);
  const nav = useAdminNav();
  const [q, setQ] = useState("");
  const [open, setOpen] = useState(false);
  if (!state.data) return null;

  const models = state.data.models ?? [];
  const rows = filterRows(models, q, (m) => m.name);
  const columns: Column<Model>[] = [
    { key: "name", header: "模型名", render: (row) => row.name },
    {
      key: "upstream",
      header: "上游",
      width: 140,
      render: (row) => row.upstream || "—",
    },
    {
      key: "in",
      header: "输入价",
      width: 110,
      align: "right",
      render: (row) => row.prompt_price,
    },
    {
      key: "out",
      header: "输出价",
      width: 110,
      align: "right",
      render: (row) => row.completion_price,
    },
    {
      key: "cr",
      header: "缓存读",
      width: 100,
      align: "right",
      render: (row) => row.cache_read_price,
    },
    {
      key: "cw",
      header: "缓存写",
      width: 100,
      align: "right",
      render: (row) => row.cache_write_price,
    },
    {
      key: "status",
      header: "状态",
      width: 96,
      render: (row) => (
        <StatusBadge
          info={
            row.enabled
              ? { label: "启用", tone: "ok" }
              : { label: "停用", tone: "neutral" }
          }
        />
      ),
    },
  ];

  return (
    <>
      <PageHeader
        title="模型定价"
        subtitle={`共 ${models.length} 个；单价用于把开销折算成钱`}
        actions={<Button onClick={() => setOpen(true)}>＋ 新增模型</Button>}
      />
      {state.data.me.main && <LocalModelsCard />}
      <Toolbar>
        <SearchField
          value={q}
          onChange={setQ}
          placeholder="搜索模型名"
          className="max-w-[320px]"
        />
      </Toolbar>
      <DataTable
        rows={rows}
        rowKey={(row) => row.name}
        onRowClick={(row) => nav.go({ k: "model", name: row.name })}
        empty={
          <span className="text-[13px] text-muted-foreground">
            没有匹配的模型。
          </span>
        }
        columns={columns}
      />
      <AddModelDialog
        open={open}
        onClose={() => setOpen(false)}
        upstreams={(state.data.upstreams ?? []).filter((u) => u.status)}
      />
    </>
  );
}

function AddModelDialog({
  open,
  onClose,
  upstreams,
}: {
  open: boolean;
  onClose: () => void;
  upstreams: Upstream[];
}) {
  const run = useRunFeedback();
  const mut = useModelMutation();
  const [upstream, setUpstream] = useState(upstreams[0]?.name ?? "");
  const [modelId, setModelId] = useState("");
  const [modelIds, setModelIds] = useState<string[]>([]);
  const [modelsLoading, setModelsLoading] = useState(false);
  const [modelsError, setModelsError] = useState("");
  const [modelsReload, setModelsReload] = useState(0);
  const [pp, setPp] = useState("");
  const [cp, setCp] = useState("");
  const [crp, setCrp] = useState("");
  const [cwp, setCwp] = useState("");
  const upstreamId = upstreams.find((u) => u.name === upstream)?.id;
  const valid = upstream !== "" && modelId !== "" && !modelsLoading && modelsError === "";

  useEffect(() => {
    if (!open || upstreamId === undefined) {
      setModelIds([]);
      setModelsLoading(false);
      setModelsError("");
      return;
    }
    let alive = true;
    setModelIds([]);
    setModelId("");
    setModelsLoading(true);
    setModelsError("");
    api<UpstreamModelsResp>("upstream", { action: "models", id: upstreamId })
      .then((resp) => {
        if (!alive) return;
        if (resp.ok === false) {
          setModelsError(resp.error || "获取模型列表失败");
          return;
        }
        const list = resp.models ?? [];
        setModelIds(list);
        if (list.length === 0) setModelsError("上游没有返回可用模型");
      })
      .catch((err: unknown) => {
        if (!alive) return;
        setModelsError(err instanceof Error ? err.message : "获取模型列表失败");
      })
      .finally(() => {
        if (alive) setModelsLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [open, upstreamId, modelsReload]);

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!next) onClose(); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>新增模型</DialogTitle>
        </DialogHeader>
        <div className="grid gap-4">
          <div className="flex flex-col gap-1">
            <Label htmlFor="addmodel-upstream">上游</Label>
            <Select value={upstream} onValueChange={setUpstream}>
              <SelectTrigger id="addmodel-upstream" aria-label="上游">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {upstreams.map((u) => (
                  <SelectItem key={u.name} value={u.name}>
                    {u.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="addmodel-id">模型 ID（来自上游）</Label>
            {modelsLoading ? (
              <span className="text-[12px] text-muted-foreground">正在从上游获取模型列表…</span>
            ) : modelsError !== "" ? (
              <div className="rounded-md border border-destructive/40 p-3 text-[12px] text-destructive">
                <p>{modelsError}</p>
                <Button
                  type="button"
                  variant="outline"
                  className="mt-2"
                  onClick={() => setModelsReload((n) => n + 1)}
                >
                  重试
                </Button>
              </div>
            ) : (
              <Select value={modelId} onValueChange={setModelId}>
                <SelectTrigger id="addmodel-id" aria-label="模型 ID">
                  <SelectValue placeholder="选择模型" />
                </SelectTrigger>
                <SelectContent>
                  {modelIds.map((id) => (
                    <SelectItem key={id} value={id}>
                      {id}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          </div>
          <div className="grid grid-cols-2 gap-4">
            <div className="flex flex-col gap-1">
              <Label htmlFor="addmodel-pp">输入价（每百万 token）</Label>
              <Input id="addmodel-pp" value={pp} onChange={(e) => setPp(e.target.value)} />
            </div>
            <div className="flex flex-col gap-1">
              <Label htmlFor="addmodel-cp">输出价</Label>
              <Input id="addmodel-cp" value={cp} onChange={(e) => setCp(e.target.value)} />
            </div>
            <div className="flex flex-col gap-1">
              <Label htmlFor="addmodel-crp">缓存读价</Label>
              <Input id="addmodel-crp" value={crp} onChange={(e) => setCrp(e.target.value)} />
            </div>
            <div className="flex flex-col gap-1">
              <Label htmlFor="addmodel-cwp">缓存写价</Label>
              <Input id="addmodel-cwp" value={cwp} onChange={(e) => setCwp(e.target.value)} />
            </div>
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>取消</Button>
          <Button
            disabled={!valid || mut.isPending}
            onClick={() => {
              run(
                mut.mutateAsync({
                  action: "add",
                  upstream,
                  model_id: modelId,
                  prompt_price: pp.trim(),
                  completion_price: cp.trim(),
                  cache_read_price: crp.trim(),
                  cache_write_price: cwp.trim(),
                }),
                "已新增",
              );
              setModelId("");
              setPp("");
              setCp("");
              setCrp("");
              setCwp("");
              onClose();
            }}
          >
            新增
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function ModelDetailView({ name }: { name: string }) {
  const state = useMiniState(true);
  const run = useRunFeedback();
  const mut = useModelMutation();
  if (!state.data) return null;

  const model = (state.data.models ?? []).find((m) => m.name === name);
  if (!model) {
    return (
      <CardBlock>
        <span className="text-sm text-muted-foreground">模型不存在。</span>
      </CardBlock>
    );
  }
  return <ModelDetailBody key={model.name} model={model} run={run} mut={mut} />;
}

function ModelDetailBody({
  model,
  run,
  mut,
}: {
  model: Model;
  run: (p: Promise<unknown>, ok?: string) => void;
  mut: ReturnType<typeof useModelMutation>;
}) {
  const [pp, setPp] = useState(String(model.prompt_price));
  const [cp, setCp] = useState(String(model.completion_price));
  const [crp, setCrp] = useState(String(model.cache_read_price));
  const [cwp, setCwp] = useState(String(model.cache_write_price));
  useEffect(() => {
    setPp(String(model.prompt_price));
    setCp(String(model.completion_price));
    setCrp(String(model.cache_read_price));
    setCwp(String(model.cache_write_price));
  }, [model]);

  return (
    <>
      <PageHeader
        title={model.name}
        subtitle={
          model.upstream
            ? `上游 ${model.upstream} · 模型 ID ${model.model_id}`
            : "旧格式模型（无上游前缀）"
        }
        actions={
          <StatusBadge
            info={
              model.enabled
                ? { label: "启用", tone: "ok" }
                : { label: "停用", tone: "neutral" }
            }
          />
        }
      />

      <CardBlock
        title="启用"
        actions={
          <Switch
            aria-label="启用模型"
            checked={model.enabled}
            disabled={mut.isPending}
            onCheckedChange={(checked) =>
              run(
                mut.mutateAsync({
                  action: "update",
                  name: model.name,
                  enabled: checked,
                }),
                checked ? "已启用" : "已停用",
              )
            }
          />
        }
      >
        <span className="text-[13px] text-muted-foreground">
          只有启用的模型能出现在判定/复判模型选择里。
        </span>
      </CardBlock>

      <CardBlock
        title="初判提示词简化为一句话"
        actions={
          <Switch
            aria-label="简化初判提示词"
            checked={model.simple_instructions}
            disabled={mut.isPending}
            onCheckedChange={(checked) =>
              run(
                mut.mutateAsync({
                  action: "update",
                  name: model.name,
                  simple_instructions: checked,
                }),
                checked ? "已简化" : "已还原完整提示词",
              )
            }
          />
        }
      >
        <span className="text-[13px] text-muted-foreground">
          给微调过的初判模型用：is_ad 的 instructions
          换成一句「是不是广告」，判定选项与 state 不变。
          同一判定列表里标没标混着时，每次尝试按当前模型各自生效；复判提示词不受影响。
        </span>
      </CardBlock>

      <CardBlock
        title="思考强度"
        actions={
          <Select
            value={
              model.reasoning_effort === ""
                ? REASONING_EFFORT_UNSET
                : model.reasoning_effort
            }
            disabled={mut.isPending}
            onValueChange={(next) => {
              const effort = next === REASONING_EFFORT_UNSET ? "" : next;
              run(
                mut.mutateAsync({
                  action: "update",
                  name: model.name,
                  reasoning_effort: effort,
                }),
                effort ? `思考强度 ${effort}` : "不传思考强度",
              );
            }}
          >
            <SelectTrigger aria-label="思考强度">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={REASONING_EFFORT_UNSET}>不填</SelectItem>
              {REASONING_EFFORTS.map((effort) => (
                <SelectItem key={effort} value={effort}>
                  {effort}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        }
      >
        <span className="text-[13px] text-muted-foreground">
          不填不发，模型按自己的默认思考。按渠道翻成各家字段：OpenAI 的
          reasoning_effort、Responses 的 reasoning.effort、Anthropic 的
          output_config.effort（Gemini / Cloudflare 原生渠道不支持）。
          模型不认这个参数时自动去掉重发，并记一条警告日志。
        </span>
      </CardBlock>

      <CardBlock title="单价">
        <div className="grid max-w-[720px] grid-cols-[repeat(auto-fit,minmax(200px,1fr))] gap-4">
          <div className="flex flex-col gap-1">
            <Label htmlFor="model-pp">输入价</Label>
            <Input id="model-pp" value={pp} onChange={(e) => setPp(e.target.value)} />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="model-cp">输出价</Label>
            <Input id="model-cp" value={cp} onChange={(e) => setCp(e.target.value)} />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="model-crp">缓存读价</Label>
            <Input id="model-crp" value={crp} onChange={(e) => setCrp(e.target.value)} />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="model-cwp">缓存写价</Label>
            <Input id="model-cwp" value={cwp} onChange={(e) => setCwp(e.target.value)} />
          </div>
        </div>
        <div className="mt-4">
          <Button
            disabled={mut.isPending}
            onClick={() =>
              run(
                mut.mutateAsync({
                  action: "update",
                  name: model.name,
                  prompt_price: pp.trim(),
                  completion_price: cp.trim(),
                  cache_read_price: crp.trim(),
                  cache_write_price: cwp.trim(),
                }),
                "已保存",
              )
            }
          >
            保存单价
          </Button>
        </div>
      </CardBlock>

      <CardBlock title="其他">
        <InfoList
          items={[
            { label: "模型名", value: model.name },
            { label: "上游", value: model.upstream || "—" },
            { label: "模型 ID", value: model.model_id || "—" },
          ]}
        />
        <div className="mt-4">
          <ConfirmButton
            variant="outlined"
            color="error"
            danger
            title="删除模型"
            description="删除后引用它的判定/复判列表需要重新配置。"
            confirmLabel="删除"
            disabled={mut.isPending}
            onConfirm={() =>
              run(
                mut.mutateAsync({ action: "remove", name: model.name }),
                "已删除",
              )
            }
          >
            删除模型
          </ConfirmButton>
        </div>
      </CardBlock>
    </>
  );
}
