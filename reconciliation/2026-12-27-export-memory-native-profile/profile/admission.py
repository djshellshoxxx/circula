"""Pure per-package exact lifecycle oracle. Synthetic PASS is never qualification."""
def require(ok,message):
    if not ok:raise ValueError(message)

def validate_events(events,contract):
    package=contract['package'];selected=contract['selected_roots'];subs=contract['required_subtests'];ids=set(selected)|set(subs)
    require(package in ('github.com/djshellshoxxx/circula/internal/api','github.com/djshellshoxxx/circula/internal/service'),'exact package')
    expected=(2,5) if package.endswith('/api') else (1,0)
    require((len(selected),len(subs))==expected and len(ids)==sum(expected),'exact identity counts')
    require(len(set(selected))==len(selected) and len(set(subs))==len(subs) and not set(selected)&set(subs),'unique root/sub identities')
    require(all(t.rsplit('/',1)[0] in ids for t in subs),'subtest parent')
    require(type(events) is list and events,'events required')
    started=set();ended=set();paused=set();package_started=False;package_passed=False;chunks=[]
    for i,event in enumerate(events):
        require(type(event) is dict and event.get('Package')==package,'package identity')
        require(not package_passed,'event after package terminal')
        action,name=event.get('Action'),event.get('Test')
        require('Test' not in event or type(name) is str and bool(name),'present Test must be nonempty text')
        require(package_started or action=='start' and not name and i==0,'initial package start')
        require(action not in ('fail','skip'),'zero fail/skip')
        if action=='output':
            require(type(event.get('Output')) is str,'output text');chunks.append(event['Output'])
            require(not any(m in event['Output'].lower() for m in ('data race','fatal error:','panic:')),'runtime diagnostic')
        if not name:
            if action=='start':require(not package_started,'duplicate package start');package_started=True
            elif action=='pass':require(started==ended==ids and not paused,'incomplete identities');package_passed=True
            else:require(action=='output','package action')
            continue
        require(name in ids,'unexpected identity')
        if action=='run':
            require(name not in started,'duplicate run')
            if '/' in name:require(name.rsplit('/',1)[0] in started-ended-paused,'child lifecycle')
            started.add(name);continue
        require(name in started-ended,'test lifecycle')
        if action=='output':pass
        elif action=='pass':
            require(name not in paused and all(t in ended for t in ids if t.startswith(name+'/')),'terminal before children or while paused');ended.add(name)
        elif action=='pause':require(name not in paused,'duplicate pause');paused.add(name)
        elif action=='cont':require(name in paused,'cont without pause');paused.remove(name)
        else:raise ValueError('unexpected action')
    require(package_passed and started==ended==ids,'missing package/identities')
    require(not any(m in ''.join(chunks).lower() for m in ('data race','fatal error:','panic:')),'split diagnostic')
    return {'PASS_identities':len(ids),'PASS_roots':len(selected),'PASS_subtests':len(subs),'package_PASS':1,'terminals':len(ids)+1,'skip':0,'fail':0,'full_suite':False}
