"use strict";

importScripts("./wasm_exec.js");
globalThis.process.cwd = () => "/work";

const encoder = new TextEncoder();
const flags = {O_WRONLY:1,O_RDWR:2,O_CREAT:64,O_EXCL:128,O_TRUNC:512,O_APPEND:1024,O_DIRECTORY:65536};

function createFS(initial, output) {
  const files = new Map([...initial].map(([name, data]) => [name, {data, size:data.length}]));
  const directories = new Set(["/", "/work", "/stdlib", "/goroot", "/dev", "/tmp"]);
  const descriptors = new Map();
  let nextFD = 3;
  const pathOf = input => {
    const components = [];
    const absolute = input.startsWith("/") ? input : "/work/" + input;
    for (const part of absolute.split("/")) {
      if (part === "..") components.pop();
      else if (part && part !== ".") components.push(part);
    }
    return "/" + components.join("/");
  };
  function unavailable(callback, code="ENOENT") {
    callback(Object.assign(new Error(code), {code}));
  }
  function stat(size, directory=false) {
    const type = directory ? 0o040755 : 0o100644;
    return {size,mode:type,dev:0,ino:1,nlink:1,uid:0,gid:0,rdev:0,blksize:4096,
      blocks:Math.ceil(size/512),atimeMs:0,mtimeMs:0,ctimeMs:0,isDirectory:()=>directory};
  }
  function grow(file, size) {
    if (size <= file.data.length) return;
    const next = new Uint8Array(Math.max(size, file.data.length * 2, 4096));
    next.set(file.data.subarray(0, file.size));
    file.data = next;
  }
  const fs = {
    constants:flags,
    open(path, mode, permission, callback) {
      const name=pathOf(path);
      const directory=directories.has(name);
      let file=files.get(name);
      if (!directory && !file) {
        if (!(mode & flags.O_CREAT)) return unavailable(callback);
        file={data:new Uint8Array(0),size:0};
        files.set(name,file);
      } else if ((mode & flags.O_EXCL) && (mode & flags.O_CREAT)) {
        return unavailable(callback,"EEXIST");
      }
      if (file && (mode & flags.O_TRUNC)) file.size=0;
      const fd=nextFD++;
      descriptors.set(fd,{file,directory,offset:file && (mode & flags.O_APPEND) ? file.size : 0});
      callback(null,fd);
    },
    close(fd,callback) { descriptors.delete(fd); callback(null); },
    read(fd,buffer,offset,length,position,callback) {
      const entry=descriptors.get(fd);
      if (!entry?.file) return fd===0 ? callback(null,0) : unavailable(callback,"EBADF");
      const start=position ?? entry.offset;
      const len=Math.min(length,Math.max(0,entry.file.size-start));
      buffer.set(entry.file.data.subarray(start,start+len),offset);
      if (position==null) entry.offset+=len;
      callback(null,len);
    },
    write(fd,buffer,offset,length,position,callback) {
      const bytes=buffer.subarray(offset,offset+length);
      if (fd===1 || fd===2) { callback(null,fs.writeSync(fd,bytes)); return; }
      const entry=descriptors.get(fd);
      if (!entry?.file) return unavailable(callback,"EBADF");
      const start=position ?? entry.offset;
      const end=start+length;
      grow(entry.file,end);
      if (start>entry.file.size) entry.file.data.fill(0,entry.file.size,start);
      entry.file.data.set(bytes,start);
      entry.file.size=Math.max(entry.file.size,end);
      if (position==null) entry.offset=end;
      callback(null,length);
    },
    writeSync(fd,bytes) { output(fd,bytes); return bytes.length; },
    fstat(fd,callback) {
      const entry=descriptors.get(fd);
      if (fd<3) return callback(null,stat(0));
      return entry ? callback(null,stat(entry.file?.size ?? 0,entry.directory)) : unavailable(callback,"EBADF");
    },
    stat(path,callback) {
      const name=pathOf(path);
      if (directories.has(name)) return callback(null,stat(0,true));
      const file=files.get(name);
      return file ? callback(null,stat(file.size)) : unavailable(callback);
    },
    lstat(path,callback) { fs.stat(path,callback); },
    mkdir(path,mode,callback) {
      directories.add(pathOf(path));
      callback(null);
    },
    readdir(path,callback) {
      const name=pathOf(path);
      if (!directories.has(name)) return unavailable(callback);
      const prefix=name==="/" ? "/" : name+"/";
      const children=[...files.keys(),...directories].filter(file=>file!==name && file.startsWith(prefix))
        .map(file=>file.slice(prefix.length).split("/")[0]).filter(Boolean);
      callback(null,[...new Set(children)]);
    },
    unlink(path,callback) { files.delete(pathOf(path)); callback(null); },
    chmod(path,mode,callback) { callback(null); },
    fchmod(fd,mode,callback) { callback(null); },
    ftruncate(fd,size,callback) {
      const entry=descriptors.get(fd);
      if (!entry?.file) return unavailable(callback,"EBADF");
      grow(entry.file,size);
      if (size>entry.file.size) entry.file.data.fill(0,entry.file.size,size);
      entry.file.size=size;
      callback(null);
    },
    fsync(fd,callback) { callback(null); },
  };
  return {
    fs,
    file(name) {
      const file=files.get(name);
      if (!file) throw Error("Go 工具未生成 " + name);
      return file.data.subarray(0,file.size);
    },
  };
}

async function checkedFetch(path) {
  const response=await fetch(path);
  if (!response.ok) throw Error("无法下载 Go 浏览器工具链（HTTP " + response.status + "）");
  return response;
}

async function unpack(path) {
  const response=await checkedFetch(path);
  return response.body.pipeThrough(new DecompressionStream("gzip"));
}

async function loadTool(path) {
  const body=await unpack(path);
  return WebAssembly.compileStreaming(new Response(body,{headers:{"Content-Type":"application/wasm"}}));
}

let toolchain;
async function loadToolchain() {
  if (!toolchain) {
    try {
      const [compile,link,config,archiveStream]=await Promise.all([
        loadTool("./assets/compile.wasm.gz"),
        loadTool("./assets/link.wasm.gz"),
        checkedFetch("./assets/stdlib.json").then(response=>response.json()),
        unpack("./assets/stdlib.bin.gz"),
      ]);
      const archive=new Uint8Array(await new Response(archiveStream).arrayBuffer());
      const files=config.index.map(([name,start,length]) => [name,archive.subarray(start,start+length)]);
      files.push(["/importcfg",encoder.encode(config.importcfg)]);
      toolchain={compile,link,files};
    } catch (err) {
      throw Error("无法加载 Go 浏览器工具链\n" + err.message);
    }
  }
  return toolchain;
}

async function execute(module, argv, fs) {
  globalThis.fs=fs;
  const go=new Go();
  go.argv=argv;
  go.env={GOOS:"js",GOARCH:"wasm",GOROOT:"/goroot",GOMAXPROCS:"1",TMPDIR:"/tmp"};
  let code=0;
  go.exit=value=>{code=value;};
  const instance=await WebAssembly.instantiate(module,go.importObject);
  await go.run(instance);
  return code;
}

async function build(source) {
  const tools=await loadToolchain();
  const decoder=new TextDecoder();
  let log="";
  const store=createFS([...tools.files, ["/work/main.go", encoder.encode(source)]], (_,bytes)=>{
    if (log.length<16000) log+=decoder.decode(bytes,{stream:true});
  });
  const compile=["compile","-p","main","-importcfg","/importcfg","-o","/work/main.a","/work/main.go"];
  if (await execute(tools.compile,compile,store.fs)) throw Error("Go 编译失败\n"+log+decoder.decode());
  const link=["link","-s","-w","-buildmode=exe","-importcfg","/importcfg","-o","/work/simulation.wasm","/work/main.a"];
  if (await execute(tools.link,link,store.fs)) throw Error("Go 链接失败\n"+log+decoder.decode());
  return WebAssembly.compile(store.file("/work/simulation.wasm"));
}

async function simulate(module, task, scenario) {
  const stdout=new TextDecoder(), stderr=new TextDecoder();
  let pending="", diagnostic="", last;
  const actual=task.test ? "test" : "live";
  const store=createFS([], (fd,bytes)=>{
    if (fd===2) { if (diagnostic.length<4000) diagnostic+=stderr.decode(bytes,{stream:true}); return; }
    if (fd!==1) return;
    pending+=stdout.decode(bytes,{stream:true});
    let newline;
    while ((newline=pending.indexOf("\n"))!==-1) {
      const line=pending.slice(0,newline);
      pending=pending.slice(newline+1);
      last=JSON.parse(line);
      if (!task.test) self.postMessage({frame:last});
    }
  });
  const argv=["simulation",task.protocol,scenario,String(task.seed),actual,task.exercise];
  if (await execute(module,argv,store.fs)) throw Error("Go 仿真运行失败\n"+diagnostic+stderr.decode());
  if (task.test) {
    if (!last) throw Error("Go 仿真未返回测试结果");
    self.postMessage({frame:{...last,scenario}});
  }
}

self.onmessage=async ({data})=>{
  try {
    const module=await build(data.source);
    self.postMessage({status:"running"});
    for (const scenario of data.scenarios) await simulate(module,data,scenario);
    self.postMessage({status:"done"});
  } catch (error) {
    self.postMessage({status:"error",error:error.message});
  }
};
