#!/usr/bin/env python3
"""Create an isolated workspace and fake CLIs for visual QA. No real agents or gh calls."""
import json, os, pathlib, shutil, subprocess, sys, uuid
root = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else '/tmp/orchestra-visual')
root.mkdir(parents=True, exist_ok=True)
tools_only = '--tools-only' in sys.argv[2:]
folder, site = root / 'workspace', root / 'site'
for directory in (folder, site): directory.mkdir(exist_ok=True)
if not tools_only:
 for directory, remote in ((folder, 'orchestra'), (site, 'site')):
  subprocess.run(['/usr/bin/git', 'init', '-q', str(directory)], check=True)
  subprocess.run(['/usr/bin/git', '-C', str(directory), 'config', '--local', 'remote.origin.url', f'https://github.com/example/{remote}.git'], check=True)
bin_dir = root / 'bin'
bin_dir.mkdir(exist_ok=True)
python = shutil.which('python3')
agent = root / 'agent.py'
agent.write_text('''import json, os, sys, tty, uuid
# Sign-in commands only touch a marker in the profile's config folder; no account is contacted.
command, args = sys.argv[1], sys.argv[2:]
home = os.environ.get({'claude':'CLAUDE_CONFIG_DIR','codex':'CODEX_HOME','cursor-agent':'CURSOR_CONFIG_DIR'}.get(command,'')) or os.path.dirname(os.path.abspath(__file__))
marker = os.path.join(home, command + '-signed-in')
if command == 'cursor-agent' and args[:1] == ['status']:
 print('{"isAuthenticated":'+('true' if os.path.exists(marker) else 'false')+'}'); sys.exit(0)
if args[:2] in (['auth','status'], ['login','status']): sys.exit(0 if os.path.exists(marker) else 1)
if args[:2] == ['auth','login'] or args[:1] == ['login']:
 open(marker,'w').write('fixture'); print('Fixture: signed in. No account was contacted.'); sys.exit(0)
if command == 'cursor-agent' and args[:1] == ['create-chat']: print(str(uuid.uuid4())); sys.exit(0)
if args[:1] == ['--version']: print('Orchestra demo CLI 1.0'); sys.exit(0)
if not os.environ.get('ORCHESTRA_AGENT_ID_FILE'):
 print('Fixture: account and model queries are simulated.', file=sys.stderr); sys.exit(1)
identifier = next((sys.argv[i+1] for i,x in enumerate(sys.argv[:-1]) if x in ('--resume','--session-id','--session','--conversation','--resume-id','--name')), str(uuid.uuid4()))
open(os.environ['ORCHESTRA_AGENT_ID_FILE'],'w').write(identifier)
open(os.environ['ORCHESTRA_STATUS_FILE'],'w').write('waiting')
# Pi reports how much of a simulated 200,000-token context window the conversation uses.
if command == 'pi' and os.environ.get('ORCHESTRA_CONTEXT_FILE'):
 import time
 open(os.environ['ORCHESTRA_CONTEXT_FILE'],'w').write(json.dumps({'version':1,'conversationID':identifier,'model':'fixture/model','tokens':84213,'contextWindow':200000,'observedAt':int(time.time()*1000)-180000}))
if args[:1] in (['app-server'], ['acp']):
 acp = command == 'agy'
 def rpc(**frame):
  if acp: frame['jsonrpc'] = '2.0'
  print(json.dumps(frame), flush=True)
 prompt_id = None
 turn_id = None
 def notice(method, **params):
  if acp: params['sessionId'] = identifier
  else: params.update(threadId=identifier, turnId=turn_id)
  rpc(method=method, params=params)
 def finish(cancelled=False):
  if acp:
   rpc(id=prompt_id,result={'stopReason':'cancelled' if cancelled else 'end_turn'})
  else:
   notice('turn/completed', turn={'id':turn_id})
 for line in sys.stdin:
  message = json.loads(line)
  method, req_id = message.get('method'), message.get('id')
  params = message.get('params', {})
  if method == 'initialize':
   rpc(id=req_id,result={'protocolVersion':1,'agentCapabilities':{'sessionCapabilities':{'resume':{}}}})
  elif method in ('thread/start','thread/resume','session/new','session/resume'):
   identifier = params.get('threadId', params.get('sessionId', identifier))
   rpc(id=req_id,result={'thread':{'id':identifier},'sessionId':identifier})
  elif method in ('turn/start','session/prompt'):
   prompt_id, turn_id = req_id, str(uuid.uuid4())
   block = {'type':'text','text':'## Fixture response\\n\\nStructured tools and permissions.'}
   if acp:
    notice('session/update',update={'sessionUpdate':'agent_message_chunk','content':block})
    tool = {'toolCallId':turn_id,'title':'Read fixture file','rawInput':{'path':'README.md'}}
    notice('session/update',update={'sessionUpdate':'tool_call',**tool,'status':'pending'})
    rpc(id=1,method='session/request_permission',params={'sessionId':identifier,'toolCall':tool,'options':[
      {'optionId':'allow','kind':'allow_once','name':'Allow once'},
      {'optionId':'reject','kind':'reject_once','name':'Reject once'}]})
   else:
    rpc(id=req_id,result={'turn':{'id':turn_id}})
    notice('item/agentMessage/delta',itemId=turn_id,delta=block['text'])
    notice('item/completed',item={'id':turn_id,'type':'agentMessage','text':block['text']})
    tool_id = 'read-'+turn_id
    notice('item/started',item={'id':tool_id,'type':'commandExecution','command':'cat README.md'})
    rpc(id=1,method='item/commandExecution/requestApproval',params={
      'threadId':identifier,'turnId':turn_id,'itemId':tool_id,'command':'cat README.md'})
  elif method in ('turn/interrupt','session/cancel'):
   if req_id is not None: rpc(id=req_id,result={})
   finish(True)
  elif method is None and req_id == 1:
   if acp:
    notice('session/update',update={'sessionUpdate':'tool_call_update','toolCallId':turn_id,
      'status':'completed','rawOutput':'Isolated fixture'})
   else:
    notice('item/completed',item={'id':'read-'+turn_id,'type':'commandExecution',
      'command':'cat README.md','status':'completed','aggregatedOutput':'Isolated fixture'})
   finish()
 sys.exit(0)
if '--input-format' in args or ('--mode' in args and args[args.index('--mode')+1] == 'rpc'):
 def event(**value): print(json.dumps(value), flush=True)
 def finish():
  if command == 'pi': event(type='agent_settled')
  else: event(type='result', subtype='success', is_error=False, session_id=identifier)
 for line in sys.stdin:
  message = json.loads(line)
  kind = message.get('type')
  request = message.get('request', {})
  if kind == 'get_state':
   event(type='response', id=message.get('id'), success=True, command=kind, data={'sessionId':identifier})
  elif request.get('subtype') == 'initialize':
   event(type='control_response', response={'subtype':'success','request_id':message['request_id']})
  elif kind in ('user','prompt'):
   fence = chr(96) * 3
   text = '## Fixture response\\n\\n' + fence + 'go\\nfmt.Println("Orchestra")\\n' + fence
   block = {'type':'text','text':text}
   if command == 'pi':
    event(type='agent_start')
    event(type='message_start', message={'role':'assistant','content':[]})
    event(type='message_update', assistantMessageEvent={'type':'text_delta','delta':text})
    event(type='message_end', message={'role':'assistant','content':[block]})
    event(type='tool_execution_start', toolName='read', toolCallId=str(uuid.uuid4()), args={'path':'README.md'})
    event(type='extension_ui_request', id='fixture-approval', method='confirm',
      title='Continue with a fixture file that has a long name?', message='Read sample.txt?')
   else:
    mid, tid = str(uuid.uuid4()), str(uuid.uuid4())
    def stream(**value): event(type='stream_event',event=value)
    stream(type='message_start',message={'id':mid})
    stream(type='content_block_start',index=0,content_block={'type':'text','text':''})
    stream(type='content_block_delta',index=0,delta={'type':'text_delta','text':text})
    event(type='assistant',message={'id':mid,'content':[block,{'type':'tool_use','id':tid,'name':'Read','input':{'file_path':'README.md'}}]})
    event(type='user',message={'content':[{'type':'tool_result','tool_use_id':tid,'content':'Isolated fixture'}]})
    event(type='control_request', request_id='fixture-approval',
      request={'subtype':'can_use_tool','tool_name':'Read','input':{'file_path':'a-very-long-fixture-directory-name/sample.txt'}})
  elif kind in ('abort','extension_ui_response','control_response') or request.get('subtype') == 'interrupt':
   finish()
 sys.exit(0)
tty.setraw(sys.stdin.fileno())
sys.stdout.write('\\x1b[?2004h\\x1b[32mIsolated Orchestra fixture\\x1b[0m\\r\\nNo model service is connected.\\r\\n❯ '); sys.stdout.flush()
while True:
 data = os.read(0,32768)
 if not data: break
 if b'\\x03' in data or b'\\x04' in data: break
 os.write(1,data.replace(b'\\r',b'\\r\\n'))
 if b'\\r' in data: os.write(1,b'\\r\\nFixture received terminal input.\\r\\n> ')
''')
for command in ['codex','claude','pi','vibe','opencode','agy','grok','cline','omp','kilo','muse','cursor-agent','copilot','aider','goose','qwen','kiro-cli','droid','kimi','amp']:
 path=bin_dir/command
 path.write_text(f'#!/bin/sh\nexec "{python}" "{agent}" {command} "$@"\n')
 path.chmod(0o700)
shell = bin_dir/'fixture-shell'
shell.write_text('#!/bin/sh\nwhile [ "$#" -gt 0 ]; do\n if [ "$1" = "-c" ]; then shift; exec /bin/sh -c "$1"; fi\n shift\ndone\n' + f'exec "{python}" "{agent}" terminal\n'); shell.chmod(0o700)
gh = bin_dir/'gh'
gh.write_text(f'''#!{python}
import datetime, json, sys
endpoint = next((x for x in sys.argv if x.startswith('repos/')), '')
if sys.argv[1:3] in (['pr','list'], ['pr','view']):
 head = sys.argv[sys.argv.index('--head')+1] if '--head' in sys.argv else 'feature/status'
 now = datetime.datetime.now(datetime.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')
 run = lambda name, workflow, conclusion, job, start='2026-10-21T17:00:00Z', end='2026-10-21T17:07:15Z': {{'__typename':'CheckRun','name':name,'workflowName':workflow,'status':'COMPLETED' if conclusion else 'IN_PROGRESS','conclusion':conclusion,'detailsUrl':f'https://github.com/example/orchestra/actions/runs/7/job/{{job}}','startedAt':start,'completedAt':end if conclusion else '0001-01-01T00:00:00Z'}}
 checks = [run('changes','CI','SUCCESS',1,end='2026-10-21T17:00:11Z'), run('server-tests (ubuntu-latest)','CI','FAILURE',2), run('build','A workflow with a very long name for compact windows','',3,start=now), run('lint','CI','SUCCESS',4,end='2026-10-21T17:01:43Z'), run('app-tests (macos)','CI','SUCCESS',5,end='2026-10-21T17:05:02Z'), run('deploy-preview','CI','SKIPPED',6), {{'__typename':'StatusContext','context':'docs/preview','state':'PENDING','targetUrl':'https://example.invalid/docs'}}]
 pr = [{{'number':43,'url':'https://github.com/example/orchestra/pull/43','title':'Update session activity indicators so each running agent shows a readable status in narrow windows','state':'OPEN','isDraft':False,'headRefName':head,'headRefOid':'0'*40,'baseRefName':'release/2026-10-a-very-long-base-branch-name','isCrossRepository':False,'mergeable':'CONFLICTING','reviewDecision':'CHANGES_REQUESTED','statusCheckRollup':checks}}]
 print(json.dumps(pr if sys.argv[2] == 'list' else pr[0]))
 sys.exit(0)
if endpoint.endswith('/logs'):
 print('\\n'.join([f'2026-10-21T17:00:{{i:02d}}.0000000Z step {{i}}' for i in range(40)] + ['2026-10-21T17:07:14.0000000Z --- FAIL: TestFixture (0.01s)', '2026-10-21T17:07:15.0000000Z ##[error]Process completed with exit code 1.']))
 sys.exit(0)
if '/annotations' in endpoint:
 print(json.dumps([{{'path':'internal/core/session.go','start_line':12,'end_line':12,'annotation_level':'failure','message':'Fixture failure'}}])); sys.exit(0)
if '/check-runs/' in endpoint:
 print(json.dumps({{'name':'server-tests (ubuntu-latest)','conclusion':'failure','html_url':'https://github.com/example/orchestra/actions/runs/7/job/2','output':{{'title':'Tests failed','summary':'1 test failed.'}}}})); sys.exit(0)
if '/reviews' in endpoint:
 print(json.dumps([[{{'id':7,'state':'CHANGES_REQUESTED','user':{{'login':'reviewer-with-a-long-handle'}},'submitted_at':'2026-10-21T18:00:00Z','body':'Cover the empty state.','body_html':'<p>Cover the empty state.</p>','html_url':'https://github.com/example/orchestra/pull/43#pullrequestreview-7'}},{{'id':8,'state':'APPROVED','user':{{'login':'maintainer'}},'submitted_at':'2026-10-21T19:00:00Z','body':'','html_url':'https://github.com/example/orchestra/pull/43#pullrequestreview-8'}}]])); sys.exit(0)
item = {{'number':42,'title':'Preserve terminal sessions when switching workspaces','state':'open','html_url':'https://github.com/example/orchestra/issues/42','updated_at':'2026-10-06T12:00:00Z','created_at':'2026-10-06T12:00:00Z','user':{{'login':'contributor'}},'labels':[{{'name':'enhancement','color':'58a6ff'}}],'assignees':[]}}
if '/releases' in endpoint: result = [{{'tag_name':'v9.0.0','name':'Orchestra 9.0.0','body':'## What changed\\n\\n* Illustrative fixture release with a long note that wraps in the update dialog by @contributor in #42','html_url':'https://github.com/example/orchestra/releases/tag/v9.0.0','prerelease':False,'draft':False,'published_at':'2026-10-06T12:00:00Z'}}]
elif '/comments' in endpoint: result = [[{{'id':1,'user':{{'login':'reviewer'}},'created_at':'2026-10-06T12:00:00Z','body':'The session owns the process.','body_html':'<p>The session owns the process.</p>'}}]]
elif '?' in endpoint: result = [[item,{{**item,'number':43,'title':'Update session activity indicators','labels':[],'pull_request':{{'html_url':'https://github.com/example/orchestra/pull/43'}}}}]] if 'state=closed' not in endpoint else [[]]
else:
 result = {{**item,'body_html':'<p>Keep processes and terminal scrollback alive when navigating between sessions.</p><pre><code>Switch workspaces → return to the same conversation</code></pre>'}}
 if '/pulls/' in endpoint: result.update(number=43,title='Update session activity indicators',html_url='https://github.com/example/orchestra/pull/43',head={{'label':'feature/status','ref':'feature/status','repo':{{'full_name':'example/orchestra'}}}},base={{'label':'release/2026-10-a-very-long-base-branch-name','ref':'release/2026-10-a-very-long-base-branch-name','repo':{{'full_name':'example/orchestra'}}}},mergeable=False,mergeable_state='dirty',changed_files=3,additions=52,deletions=12)
print(json.dumps(result))
''')
gh.chmod(0o700)
if tools_only: sys.exit(0)
pid, sid, peer, work, side, app_repo, site_repo = (str(uuid.uuid4()) for _ in range(7))
# Default and the Work profile's Claude account are signed in; the long-named profile is not.
profiles = [{'id':work,'name':'Work','emoji':'💼','folders':{a:str(root/'profiles'/'work'/a) for a in ('claude','codex')}},{'id':side,'name':'Side Projects and Open Source Contributions Account','folders':{a:str(root/'profiles'/'side-projects-and-open-source-contribut'/a) for a in ('claude','codex')}}]
for profile in profiles:
 for folder_path in profile['folders'].values(): pathlib.Path(folder_path).mkdir(parents=True, exist_ok=True, mode=0o700)
(root/'claude-signed-in').write_text('fixture'); (root/'codex-signed-in').write_text('fixture')
(root/'profiles'/'work'/'claude'/'claude-signed-in').write_text('fixture')
# A dirty worktree for the Changes pane: a commit, edits, a deletion, a rename and untracked files.
git = lambda *args, cwd=folder: subprocess.run(['/usr/bin/git', '-C', str(cwd), '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', '-c', 'commit.gpgsign=false', *args], check=True, capture_output=True)
if not (folder / 'README.md').exists():
 (folder / 'README.md').write_text('# Orchestra fixture\n\nIsolated visual QA workspace.\n')
 (folder / 'legacy.txt').write_text('Remove me\n')
 (folder / 'NOTES.md').write_text('Notes that move into docs/.\n' * 8)
 git('add', '-A'); git('commit', '-q', '-m', 'Fixture')
branch = 'orchestra/claude-code-1'
worktree = root / 'Worktrees' / 'workspace' / 'claude-code-1'
base = git('rev-parse', 'HEAD').stdout.decode().strip()
git('worktree', 'add', '-q', '-b', branch, str(worktree), base)
(worktree / 'docs').mkdir()
git('mv', 'NOTES.md', 'docs/notes.md', cwd=worktree)
(worktree / 'CHANGELOG.md').write_text('Committed by the session.\n')
git('add', '-A', cwd=worktree); git('commit', '-q', '-m', 'Session work', cwd=worktree)
(worktree / 'README.md').write_text('# Orchestra fixture\n\nIsolated visual QA workspace with a dirty worktree.\n')
(worktree / 'legacy.txt').unlink()
long = worktree / 'frontend' / 'src' / 'components' / 'a-very-long-folder-name-for-compact-window-verification'
long.mkdir(parents=True)
(long / 'SessionDiff.vue').write_text('<template><aside /></template>\n')
(worktree / 'preview.png').write_bytes(b'\x89PNG\r\n\x1a\n\x00\x00')
state = {'version':2,'selectedWorkspaceID':pid,'preferences':{'appearance':'dark','theme':'system','terminalFontSize':14,'terminalFontSmoothing':True,'terminalPaddingX':12,'terminalPaddingY':8,'sidebarWidth':280},'workspaces':[{'id':pid,'name':'Orchestra','repositories':[{'id':app_repo,'name':'workspace','directory':str(folder)},{'id':site_repo,'name':'site','directory':str(site)}],'isExpanded':True,'hasScratchpad':True,'scratchpadText':'','showsScratchpad':True,'showsGitHub':False,'selectedSessionID':sid,'profileID':work,'sessions':[{'id':sid,'name':'Claude Code 1','agent':'claude','agentSessionID':sid,'hasLaunched':True,'worktreeDirectory':str(worktree),'worktreeBranch':branch,'worktreeBase':base,'profileID':work,'repositoryID':app_repo},{'id':peer,'name':'Codex 1','agent':'codex','hasLaunched':False,'profileID':side,'repositoryID':site_repo}]}],'profiles':profiles}
(root/'state.json').write_text(json.dumps(state,indent=2))
print(f'Fixture created at {root}. Launch with ORCHESTRA_STATE_FILE={root}/state.json, SHELL={shell}, and PATH={bin_dir}:$PATH.')
