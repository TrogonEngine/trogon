// Read-only project mount for Go's js/wasm os package. Preserve wasm_exec's
// console and load a project's bytes only when a file is opened.
function mountProject(files) {
 const nodes=new Map(), handles=new Map()
 let next=3
 const key=p=>p.split("/").reduce((a,s)=>{if(s==="..")a.pop();else if(s&&s!==".")a.push(s);return a},[]).join("/")
 function add(name,dir){
   if(!nodes.has(name)) nodes.set(name,{ino:nodes.size+1,name,dir,children:new Set()})
   return nodes.get(name)
 }
 add("",true)
 for(const name of files){
   let parent=nodes.get("")
   const parts=name.split("/")
   for(const [i,part] of parts.entries()){
     parent.children.add(part)
     parent=add(key(parent.name+"/"+part),i<parts.length-1)
   }
 }
 const error=code=>Object.assign(Error(code),{code})
 async function load(node){
   if(!node)throw error("ENOENT")
   if(!node.dir&&!node.data){
     const url="data/"+node.name.split("/").map(encodeURIComponent).join("/")
     const r=await fetch(url)
     if(!r.ok)throw error("EIO")
     node.data=new Uint8Array(await r.arrayBuffer())
   }
   return node
 }
 const stat=n=>({ino:n.ino,dev:1,mode:n.dir?0o40555:0o100444,nlink:1,uid:0,gid:0,rdev:0,
   size:n.data?.length||0,blksize:4096,blocks:Math.ceil((n.data?.length||0)/512),
   atimeMs:0,ctimeMs:0,mtimeMs:0,isDirectory:()=>n.dir})
 const query=(p,cb)=>load(nodes.get(key(p))).then(n=>cb(null,stat(n)),e=>cb(e))
 process.cwd=()=>"/"
 path.resolve=(...p)=>"/"+key(p.join("/"))
 Object.assign(fs,{
   constants:{O_WRONLY:1,O_RDWR:2,O_CREAT:64,O_TRUNC:512,O_APPEND:1024,O_EXCL:128,O_DIRECTORY:65536},
   stat:query,lstat:query,
   open(p,flags,mode,cb){
     if(flags&~65536)return cb(error("EROFS"))
     load(nodes.get(key(p))).then(n=>{
       if(flags&&!n.dir)return cb(error("ENOTDIR"))
       const fd=next++; handles.set(fd,{n,pos:0});cb(null,fd)
     },e=>cb(e))
   },
   fstat(fd,cb){const h=handles.get(fd);h?cb(null,stat(h.n)):cb(error("EBADF"))},
   readdir(p,cb){const n=nodes.get(key(p));n?.dir?cb(null,[...n.children]):cb(error(n?"ENOTDIR":"ENOENT"))},
   close(fd,cb){cb(handles.delete(fd)?null:error("EBADF"))},
   read(fd,buf,off,len,pos,cb){
     const h=handles.get(fd)
     if(!h||h.n.dir)return cb(error(h?"EISDIR":"EBADF"))
     const at=pos??h.pos, part=h.n.data.subarray(at,at+len)
     buf.set(part,off)
     if(pos===null)h.pos+=part.length
     cb(null,part.length)
   }
 })
}
