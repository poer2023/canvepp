'use client';
import { ChevronDown, Clock3 } from 'lucide-react';
import type { ReactNode } from 'react';
import type { AssetVersion, CanvasNode, Run } from '@/domain/types';
export function RunHistory({runs,nodes,assets,selectedId,onSelect,onView,status,children}:{runs:Run[];nodes:CanvasNode[];assets:AssetVersion[];selectedId?:string;onSelect:(run?:Run)=>void;onView:(id:string)=>void;status:(run:Run)=>string;children:ReactNode}) {
    return <div className="run-history-scroll" aria-label="生成历史">{!runs.length?<div className="library-empty"><Clock3 size={26} strokeWidth={1.2}/><span>还没有生成记录</span></div>:runs.map(run=><article key={run.id} className={`run-history-card ${selectedId===run.id?'is-open':''}`}>
        <button className="run-history-summary" aria-expanded={selectedId===run.id} onClick={()=>onSelect(selectedId===run.id?undefined:run)}><span><strong>{nodes.find(node=>node.id===run.nodeId)?.name||'已移除的图片'}</strong><small>{new Date(run.createdAt).toLocaleString('zh-CN',{month:'short',day:'numeric',hour:'2-digit',minute:'2-digit'})} · {run.assetVersionIds.length}/{run.inputSnapshot.params.n} 张</small></span><em>{status(run)}</em><ChevronDown size={13}/></button>
        {!!run.assetVersionIds.length&&<div className="run-history-images">{run.assetVersionIds.filter(id=>assets.some(a=>a.id===id)).map(id=><button key={id} aria-label="查看生成结果" onClick={()=>onView(id)}><img src={`/api/assets/${id}?thumbnail=1`} alt="生成结果" draggable={false}/></button>)}</div>}
        {selectedId===run.id&&<div className="history-run-details">{children}</div>}
    </article>)}</div>;
}
