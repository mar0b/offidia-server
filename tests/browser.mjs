// Run only against the disposable anonymous integration container.
import {spawn} from 'node:child_process'
import {mkdtempSync,rmSync,readFileSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {setTimeout as delay} from 'node:timers/promises'
import assert from 'node:assert/strict'
const url = 'http://127.0.0.1:18087/offidia.html'
const profile = mkdtempSync(tmpdir()+'/offidia-browser-')
const browser = spawn(process.env.CHROME || 'chromium', [
  '--headless','--disable-background-networking','--no-first-run',
  '--user-data-dir='+profile,'--remote-debugging-pipe'
], {stdio:['ignore','ignore','inherit','pipe','pipe']})
const closed = new Promise(resolve => browser.once('close', resolve))
let id=0, buf='', paused
const pending=new Map()
browser.stdio[4].setEncoding('utf8').on('data',chunk=>{
  const parts=(buf+chunk).split('\0')
  buf=parts.pop()
  for(const part of parts){
    const msg=JSON.parse(part)
    if(msg.method==='Debugger.paused')paused(msg.params.callFrames[0].callFrameId)
    pending.get(msg.id)?.(msg)
    pending.delete(msg.id)
  }
})
async function send(method,params={},sessionId){
  const reply=new Promise(resolve=>pending.set(++id,resolve))
  browser.stdio[3].write(JSON.stringify({id,method,params,sessionId})+'\0')
  const msg=await reply
  if(msg.error) throw Error(msg.error.message)
  return msg.result
}
async function waitFor(label, check){
  const end=Date.now()+15000
  while(Date.now()<end){
    try{
      if(await check()) return
    }catch(error){
      // A navigation can invalidate the JavaScript context between two checks.
      if(!/Execution context was destroyed|Cannot find context/.test(error.message)) throw error
    }
    await delay(150)
  }
  throw Error('Timed out waiting for '+label)
}
async function tab(){
  const {browserContextId}=await send('Target.createBrowserContext')
  const {targetId}=await send('Target.createTarget',{url,browserContextId})
  const {sessionId}=await send('Target.attachToTarget',{targetId,flatten:true})
  const run=async expression=>{
    const r=await send('Runtime.evaluate',{expression,awaitPromise:true,returnByValue:true},sessionId)
    if(r.exceptionDetails)throw Error(r.exceptionDetails.exception?.description)
    return r.result.value
  }
  // Invoke the same internal flows as upstream tests, without modifying the HTML.
  run.flow=async expression=>{
    await send('Debugger.enable',{},sessionId)
    const {result}=await send('Runtime.evaluate',{expression:'offidia.doc'},sessionId)
    await send('Debugger.setBreakpointOnFunctionCall',{objectId:result.objectId},sessionId)
    const frame=new Promise(resolve=>{paused=resolve})
    const call=run('void offidia.doc()')
    const r=await send('Debugger.evaluateOnCallFrame',{callFrameId:await frame,expression},sessionId)
    assert.ok(!r.exceptionDetails,JSON.stringify(r.exceptionDetails))
    await send('Debugger.disable',{},sessionId)
    await call
  }
  await waitFor('DAV connection',()=>run('window.offidia?.status().dav'))
  return run
}
try{
  const candidate=readFileSync('.cache/offidia.html','utf8')
  const version=html=>html.match(/^const APP_VERSION = '([^']+)'/m)[1]
  const previous=process.env.PREVIOUS_HTML ? readFileSync(process.env.PREVIOUS_HTML,'utf8') : candidate
  if(previous!==candidate){
    const head=await fetch(url,{method:'HEAD'})
    const put=await fetch(url,{method:'PUT',headers:{'If-Match':head.headers.get('etag')},body:previous})
    assert.equal(put.status,204)
  }
  const a=await tab(), b=await tab()
  assert.equal(await a('offidia.version'),version(previous))
  await b('fetch(location.href).then(async r=>{window.original={tag:r.headers.get("etag"),html:await r.text()};return true})')
  const mark='browser-'+Date.now()
  await a('offidia.setMode("edit")')
  await a(`(()=>{const d=offidia.doc();d.pages.find(p=>p.id===d.home).blocks.unshift({id:"test",type:"p",html:"${mark}"});return offidia.loadDoc(d)})()`)
  await waitFor('autosave',async ()=>(await (await fetch(url)).text()).includes(mark))
  assert.equal(await b('fetch(location.href,{method:"PUT",headers:{"If-Match":original.tag},body:original.html}).then(r=>r.status)'),412)
  assert.ok((await (await fetch(url)).text()).includes(mark))
  console.log('Browser autosave and stale second session passed')
  await a.flow('setTimeout(()=>encSetFlow(()=>window.encryptionReady=true),0)')
  await waitFor('passphrase dialog',()=>a("document.querySelectorAll('.enc-modal .enc-in').length===2"))
  await a(`document.querySelectorAll('.enc-modal .enc-in').forEach(e=>e.value='temporary test phrase');document.querySelector('.enc-modal button[type=submit]').click()`)
  await waitFor('encryption',()=>a('window.encryptionReady'))
  await a('offidia.flush().then(()=>true)')
  const encrypted=await fetch(url)
  const html=await encrypted.text()
  assert.ok(!html.includes(mark)&&html.includes('{"format":"offidia/encrypted","version":1,"docId":"'))
  console.log('Encrypted autosave passed')
  await a(`window.candidate=${JSON.stringify(candidate)};true`)
  await a.flow('setTimeout(()=>updInstall(window.candidate,updCheckHtml(window.candidate)),0)')
  await waitFor('updated editor lock screen',()=>a("!!document.querySelector('.enc-lock-card .enc-in')"))
  const updated=await fetch(url)
  assert.notEqual(updated.headers.get('etag'),encrypted.headers.get('etag'))
  assert.ok(!(await updated.text()).includes(mark))
  await a(`const field=document.querySelector('.enc-in');field.value='temporary test phrase';field.form.requestSubmit()`)
  await waitFor('unlocked note',()=>a(`window.offidia?.status().dav && offidia.docText().includes('${mark}')`))
  assert.equal(await a('offidia.version'),version(candidate))
  console.log(`Update ${version(previous)} -> ${version(candidate)}, reload and unlock passed`)
}finally{
  browser.kill()
  await closed
  // Chrome helpers can still finish profile writes after the main process exits.
  rmSync(profile, {recursive:true, force:true, maxRetries:8, retryDelay:100})
}
