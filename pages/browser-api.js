"use strict";

(() => {
  const draftKey="go-consensus-drafts:"+new URL(".",location.href).pathname;
  let metadata;
  let workspaceWorker;
  let timer;
  let drafts={};
  let state={id:0,status:"idle",frames:[]};

  async function lab() {
    if (!metadata) {
      const response=await fetch("./assets/lab.json");
      if (!response.ok) throw Error("无法加载实验模板");
      metadata=await response.json();
    }
    return metadata;
  }

  function safeExpression(code, names) {
    if (typeof code!=="string" || code.length===0 || code.length>256 || /\/[/\*]/.test(code)) {
      throw Error("请填写 1–256 字符的 Go 表达式");
    }
    const tokens=code.match(/[A-Za-z_][A-Za-z_0-9]*|[0-9][A-Za-z_0-9]*|[()!+*/%<>=&|\s-]|./gs);
    for (const token of tokens) {
      if (/^(?:[()!+*/%<>=&|\s-]|[0-9][A-Za-z_0-9]*)$/.test(token)) continue;
      if (names.includes(token) || token==="true" || token==="false") continue;
      throw Error("只可使用题目参数、整数/布尔字面量和算术、比较或布尔运算符");
    }
    return code;
  }

  function worker() {
    if (workspaceWorker) return workspaceWorker;
    workspaceWorker=new Worker("./compiler-worker.js");
    workspaceWorker.onmessage=({data})=>{
      if (data.frame) state.frames.push(data.frame);
      if (data.status) state.status=data.status;
      if (data.error) state.error=data.error;
      if (data.status==="done" || data.status==="error") clearTimeout(timer);
    };
    workspaceWorker.onerror=()=>{
      clearTimeout(timer);
      state.status="error";
      state.error="浏览器 Go 运行环境启动失败，请刷新后重试";
      workspaceWorker.terminate();
      workspaceWorker=undefined;
    };
    return workspaceWorker;
  }

  async function start(body) {
    if (state.status==="compiling" || state.status==="running") throw Error("已有实验正在运行");
    const model=await lab();
    const exercise=model.exercises.find(item=>item.id===body.exercise);
    const task=model.tasks[body.exercise];
    if (!exercise || !task.scenarios.includes(body.scenario)) throw Error("题目或场景无效");
    const answer=safeExpression(body.code,task.variables);
    const marker="/*"+task.marker+"*/";
    const begin=model.template.indexOf(marker);
    const end=model.template.indexOf("/*END*/",begin+marker.length);
    if (begin<0 || end<0) throw Error("找不到补全位置");
    // Parentheses keep a single expression in the template; gc validates the syntax and types.
    const source=model.template.slice(0,begin)+"("+answer+")"+model.template.slice(end+7);
    const activeWorker=worker();
    state={id:state.id+1,status:"compiling",frames:[]};
    clearTimeout(timer);
    timer=setTimeout(()=>{
      state.status="error";
      state.error="浏览器编译超时，请检查网络后重试";
      activeWorker.terminate();
      workspaceWorker=undefined;
    },150000);
    activeWorker.postMessage({...body,protocol:exercise.protocol,source,
      scenarios:body.test ? task.scenarios : [body.scenario]});
    return {id:state.id};
  }

  globalThis.browserLabAPI=async (path, method, body)=>{
    if (path==="exercises") return (await lab()).exercises;
    if (path==="source") {
      const bundle=await lab();
      return {source:bundle.source,file:bundle.file};
    }
    if (path==="drafts") {
      if (method==="PUT") {
        drafts=body;
        try { localStorage.setItem(draftKey,JSON.stringify(body)); } catch {}
        return {saved:true};
      }
      try { return JSON.parse(localStorage.getItem(draftKey)) || drafts; } catch { return drafts; }
    }
    if (path==="run" && method==="POST") return start(body);
    const request=new URL(path,new URL("./",location.href));
    if (request.searchParams.get("id")!==String(state.id)) throw Error("运行记录已被替换");
    const from=Number(request.searchParams.get("from"));
    return {...state,frames:state.frames.slice(from)};
  };
})();
