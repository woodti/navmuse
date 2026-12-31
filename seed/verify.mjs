// 用 X 官方 oEmbed 核实账号是否存在（串行、限速）：node verify.mjs < handles.txt > exists.json
import fs from 'fs'
const hs=[...new Set(fs.readFileSync(0,'utf8').split(/\s+/).filter(Boolean))],out={}
for(const h of hs){try{const r=await fetch('https://publish.twitter.com/oembed?url=https://twitter.com/'+h,{signal:AbortSignal.timeout(8000)});
 out[h]=r.status===200?'ok':r.status===404?'missing':'unknown:'+r.status;await r.arrayBuffer()
 if(r.status===429||r.status===403){console.error('被限流，停止',h);break}}catch(e){out[h]='unknown:'+e.name}
 await new Promise(r=>setTimeout(r,350))}
console.log(JSON.stringify(out,null,1))
