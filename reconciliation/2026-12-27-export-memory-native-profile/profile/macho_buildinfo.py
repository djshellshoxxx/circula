"""Passive thin little-endian Mach-O64 x86_64 Go inline-buildinfo decoder.

No loader, subprocess, ctypes or SDK calls. Layout and DataStart selection follow
retained official Go1.26.12 debug/macho and debug/buildinfo primary source.
Strictly rejects fat/32-bit/foreign/non-executable files and ambiguous metadata.
"""
import struct


def require(ok,message):
    if not ok:raise ValueError(message)


def parse(raw):
    require(type(raw) is bytes and len(raw)>=32,'MachO64 header')
    magic,cpu,subcpu,kind,count,total,flags,reserved=struct.unpack_from('<8I',raw)
    require(magic==0xfeedfacf and cpu==0x01000007 and kind==2 and reserved==0,'thin little-endian x86_64 MachO executable required')
    require(0<count<=4096 and total<=len(raw)-32 and total>=count*8,'load command bounds')
    cursor=32;end=32+total;segments=[];sections=[];file_ranges=[]
    for _ in range(count):
        require(cursor+8<=end,'truncated load command')
        command,size=struct.unpack_from('<II',raw,cursor)
        require(size>=8 and size%8==0 and size<=end-cursor,'load command size')
        if command==0x19:
            require(size>=72,'segment64 size')
            _,_,name,addr,memsize,offset,filesize,maxprot,prot,nsects,segflags=struct.unpack_from('<II16sQQQQiiII',raw,cursor)
            require(size==72+80*nsects and offset<=len(raw) and filesize<=len(raw)-offset,'segment64 bounds')
            debug_only=name==b'__DWARF'+b'\0'*9 and memsize==0 and maxprot==prot==0 and nsects>0 and filesize>0
            require(filesize<=memsize or debug_only,'loaded segment filesize exceeds memory size')
            require(maxprot>=0 and prot>=0 and prot&~maxprot==0,'segment protection')
            if filesize:
                require(not any(offset<b and offset+filesize>a for a,b in file_ranges),'overlapping file-backed segments')
                file_ranges.append((offset,offset+filesize))
            segments.append((addr,memsize,offset,filesize,maxprot,prot))
            for n in range(nsects):
                p=cursor+72+80*n
                sectname,segname,saddr,ssize,soffset,align,reloff,nreloc,sflags,r1,r2,r3=struct.unpack_from('<16s16sQQIIIIIIII',raw,p)
                require(segname==name and addr<=saddr,'section segment/address')
                require(debug_only or ssize<=memsize-(saddr-addr),'section virtual bounds')
                if debug_only:require(sflags&0x02000000 and sflags&0xff not in (1,12,18) and sectname.rstrip(b'\0')!=b'__go_buildinfo','nonloaded DWARF must contain only file-backed DEBUG sections, never buildinfo')
                # Zerofill sections have no file bytes. Buildinfo cannot be zerofill.
                if sflags&0xff not in (1,12,18):
                    require(offset<=soffset and ssize<=offset+filesize-soffset and soffset<=len(raw),'section file bounds')
                    require(saddr-addr==soffset-offset,'section virtual/file mapping')
                if sectname.rstrip(b'\0')==b'__go_buildinfo':
                    require(sflags&0xff not in (1,12,18),'zero-filled buildinfo section')
                    sections.append((saddr,ssize,soffset))
        cursor+=size
    require(cursor==end and bool(segments),'complete load commands')
    if sections:
        require(len(sections)==1,'ambiguous buildinfo sections');address,length,offset=sections[0]
    else:
        candidates=[s for s in segments if s[0] and s[3] and s[4]==s[5]==3]
        require(bool(candidates),'writable data segment required')
        address,_,offset,length,_,_=candidates[0]
    require(length>0 and offset<=len(raw) and length<=len(raw)-offset,'buildinfo data bounds')
    data=raw[offset:offset+length];magic=b'\xff Go buildinf:';matches=[];at=0
    while True:
        at=data.find(magic,at)
        if at<0:break
        if (address+at)%16==0:matches.append(at)
        at+=1
    require(len(matches)==1,'one aligned Go buildinfo header required')
    data=data[matches[0]:]
    require(len(data)>=32 and data[14]==8 and data[15]==2,'little-endian inline 64-bit Go buildinfo required')
    def string(pos):
        value=0;shift=0
        for _ in range(10):
            require(pos<len(data),'truncated varint');part=data[pos];pos+=1;value|=(part&127)<<shift
            require(shift<63 or part<=1,'uint64 varint overflow')
            if part<128:break
            shift+=7
        else:raise ValueError('oversize varint')
        require(value<=len(data)-pos,'truncated buildinfo string')
        return data[pos:pos+value],pos+value
    version,p=string(32);module,p=string(p)
    require(len(module)>=33 and module[-17:-16]==b'\n','Go module framing')
    return {'GoVersion':version.decode('utf-8'),'module_text':module[16:-16].decode('utf-8'),'format':'thin MachO64 x86_64 inline Go buildinfo','cpu':cpu,'load_commands':count,'buildinfo_data_address':address,'buildinfo_data_offset':offset}
