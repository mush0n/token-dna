import solc from 'solc'
import {readFileSync} from 'node:fs'
const bytes = readFileSync(0)
const output = JSON.parse(solc.compile(JSON.stringify({
  language:'Solidity', sources:{'Input.sol':{content:bytes.toString()}},
  settings:{outputSelection:{'*':{'':['ast']}}}
})))
type Node = Record<string, any>
const unsupported = () => { throw Error('unsupported path') }
function analyze() {
  const contracts = output.sources['Input.sol'].ast.nodes.filter((n:Node)=>n.contractKind==='contract')
  if(contracts.length!==1 || contracts[0].baseContracts.length) unsupported()
  const nodes:Node[] = contracts[0].nodes
  const entry = nodes.find(n=>n.functionSelector==='a9059cbb')!
  const ledger = nodes.find(n=>n.functionSelector==='70a08231')!.body.statements[0].expression.baseExpression.referencedDeclaration
  const facts:Node[] = []
  const env = new Map<number,string>()
  const role = (e:Node):string => {
    if(e.nodeType==='Identifier') return env.get(e.referencedDeclaration) ?? unsupported()
    if(e.memberName==='sender' && e.expression.name==='msg') return 'seller'
    if(e.kind==='typeConversion'){
      const a=e.arguments[0]
      if(e.typeDescriptions.typeString==='address' && a.kind==='number' && [0,57005].includes(Number(a.value))) return 'dead'
      return role(a)
    }
    if(e.kind==='number' && !e.subdenomination) return BigInt(e.value).toString()
    if(['*','/'].includes(e.operator)) return '('+role(e.leftExpression)+e.operator+role(e.rightExpression)+')'
    return unsupported()
  }
  function walk(block:Node, path:number[]) {
    if(path.length>12) unsupported()
    for(const s of block.statements){
      const line=bytes.subarray(0,Number(s.src.split(':')[0])).toString().split('\n').length
      const emit=(op:string,target:string,amount='')=>facts.push({op,target,amount,line,path,src:s.src})
      const e=s.expression
      if(s.nodeType==='Return' && e.value==='true' && block===entry.body) return
      if(s.nodeType==='IfStatement'){
        const c=s.condition, id=c.rightExpression?.referencedDeclaration
        if(facts.length || c.operator!=='==' || role(c.leftExpression)!=='recipient' ||
          !nodes.some(n=>n.id===id && n.stateVariable && n.typeDescriptions.typeString==='address')) unsupported()
        env.set(id,'recipient')
        emit('equal','recipient')
        walk(s.trueBody,[...path,line])
      } else if(s.nodeType==='VariableDeclarationStatement'){
        env.set(s.declarations[0].id,role(s.initialValue))
      } else if(e?.nodeType==='Assignment' && ['-=','+='].includes(e.operator) &&
                e.leftHandSide.baseExpression?.referencedDeclaration===ledger){
        emit(e.operator,role(e.leftHandSide.indexExpression),role(e.rightHandSide))
      } else if(e?.nodeType==='FunctionCall'){
        if(e.expression.memberName==='sync' && !e.arguments.length){
          emit('sync',role(e.expression.expression))
        } else {
          const fn=nodes.find(n=>n.id===e.expression.referencedDeclaration)!
          if(!['private','internal'].includes(fn.visibility) || fn.modifiers.length) unsupported()
          const args=e.arguments.map(role)
          fn.parameters.parameters.forEach((p:Node,i:number)=>env.set(p.id,args[i]))
          walk(fn.body,[...path,line])
        }
      } else unsupported()
      if(facts.length>500) unsupported()
    }
  }
  if(entry.modifiers.length) unsupported()
  entry.parameters.parameters.forEach((p:Node,i:number)=>env.set(p.id,['recipient','amount'][i]))
  walk(entry.body,[])
  return facts
}
let result
try { result={facts:analyze()} }
catch { result={error:output.errors?.some((e:Node)=>e.severity==='error')?'compile failed':'unsupported path'} }
console.log(JSON.stringify({...result,compiler:solc.version()}))
