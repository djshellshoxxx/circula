"""Deny creation, network, native-library loading and signal delivery before review imports."""
import sys,os,signal
denied=[]
def refuse(*args,**kwargs):
    denied.append('direct_signal_or_process_action');raise RuntimeError('passive review forbids signal/process action')
def audit(event,args):
    if event.startswith(('subprocess.','socket.','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','os.kill','signal.pthread_kill')) or event in ('ctypes.dlopen','ctypes.dlsym') or event=='import' and args[0] in ('runtime','qualify_macos','native_controls','formatter_fixture','macho_buildinfo'):
        denied.append(event);raise RuntimeError('forbidden passive action: '+event)
sys.addaudithook(audit)
for name in ('kill','killpg','system','fork','forkpty','posix_spawn','posix_spawnp'):
    if hasattr(os,name):setattr(os,name,refuse)
for name in ('pthread_kill','raise_signal','signal','alarm','setitimer'):
    if hasattr(signal,name):setattr(signal,name,refuse)
sys.dont_write_bytecode=True
