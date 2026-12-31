// Parse actual PTY output, including scroll operations used for incremental redraw.
const {Terminal} = require("@xterm/xterm")
const lines = require("node:readline").createInterface({input:process.stdin})
let term
async function readFrames(){
  for await(const line of lines){
    const {cols,rows,data,reset}=JSON.parse(line)
    if(reset){
      if(term) term.dispose()
      term=new Terminal({cols,rows})
    }
    if(cols!==term.cols||rows!==term.rows) term.resize(cols,rows)
    await new Promise(done=>term.write(data,done))
    const b=term.buffer.active
    const frame=Array.from({length:rows},(_,y)=>{
      const row=b.getLine(b.viewportY+y)
      return Array.from({length:cols},(_,x)=>{
        const cell=row.getCell(x)
        return [cell.getChars()||" ",cell.getFgColor(),cell.getBgColor()]
      })
    })
    console.log(JSON.stringify([b.cursorY,frame]))
  }
}
readFrames().catch(err=>{console.error(err);process.exitCode=1})
