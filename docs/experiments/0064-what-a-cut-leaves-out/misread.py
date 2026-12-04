import re,sys,glob
# A misread: an answer (an assistant message with no tool call, from the
# agent or a subagent) that says the contract's text was left out where
# the output was cut.
W=re.compile(r'omitted|elided|truncated|\[\.\.\.\]|not shown|text available|middle (?:was )?(?:cut|missing)',re.I)
def misreads(path):
    t=open(path).read().split('\n=== check')[0]
    blocks=re.split(r'\n(?====)',t)
    n=0
    for b in blocks:
        if not b.startswith('=== assistant'): continue
        if '\n[call ' in b: continue
        if W.search(b): n+=1
    return n
for d in sys.argv[1:]:
    for m in ['claude-haiku-5-5','gpt-5.6-luna','gpt-6-luna']:
        c=[misreads(f) for f in sorted(glob.glob(f'{d}/{m}/delegate_read_subagent-*.txt'))]
        print(d.rstrip('/').split('/')[-1],m,c,'trials misread:',sum(1 for x in c if x))
