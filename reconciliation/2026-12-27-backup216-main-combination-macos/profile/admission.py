"""Pure exact selected-event oracle. A synthetic PASS is never native qualification."""
PACKAGE='github.com/djshellshoxxx/circula/cmd/circula'


def require(ok,message):
    if not ok:raise ValueError(message)


def validate_events(events,contract):
    require(type(events) is list and events,'events required')
    selected=contract['selected_roots'];subs=contract['required_subtests'];identities=set(selected)|set(subs)
    require(len(selected)==len(set(selected))==31 and len(subs)==len(set(subs))==31 and len(identities)==62,'exact31root31sub62 identities')
    require(all(t.rsplit('/',1)[0] in identities for t in subs),'subtest parent')
    started=set();ended=set();paused=set();package_started=False;package_passed=False;chunks=[]
    for i,event in enumerate(events):
        require(type(event) is dict and event.get('Package')==PACKAGE,'package identity')
        require(not package_passed,'event after package terminal')
        action,name=event.get('Action'),event.get('Test')
        require('Test' not in event or type(name) is str and bool(name),'present Test must be nonempty text')
        require(package_started or action=='start' and not name and i==0,'initial package start')
        require(action not in ('fail','skip'),'zero fail/skip')
        if action=='output':
            require(type(event.get('Output')) is str,'output text');chunks.append(event['Output'])
            require(not any(m in event['Output'].lower() for m in ('data race','fatal error:','panic:','last intact archive did not survive retention')),'runtime diagnostic')
        if not name:
            if action=='start':require(not package_started,'duplicate package start');package_started=True
            elif action=='pass':require(started==ended==identities and not paused,'incomplete identities');package_passed=True
            else:require(action=='output','package action')
            continue
        require(name in identities,'unexpected identity')
        if action=='run':
            require(name not in started,'duplicate run')
            if '/' in name:require(name.rsplit('/',1)[0] in started-ended-paused,'child lifecycle')
            started.add(name);continue
        require(name in started-ended,'test lifecycle')
        if action=='output':pass
        elif action=='pass':
            require(name not in paused and all(t in ended for t in identities if t.startswith(name+'/')),'terminal before required children/while paused');ended.add(name)
        elif action=='pause':require(name not in paused,'duplicate pause');paused.add(name)
        elif action=='cont':require(name in paused,'continuation without pause');paused.remove(name)
        else:raise ValueError('unexpected action')
    require(package_passed and started==ended==identities,'missing package/identities')
    require(not any(m in ''.join(chunks).lower() for m in ('data race','fatal error:','panic:','last intact archive did not survive retention')),'split diagnostic')
    return {'PASS_identities':62,'PASS_roots':31,'PASS_subtests':31,'package_PASS':1,'terminals':63,'skip':0,'fail':0,'full_suite':False}
