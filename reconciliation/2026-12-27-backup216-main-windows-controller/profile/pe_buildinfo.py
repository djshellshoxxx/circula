"""Passive independent PE32+ amd64 Go inline-buildinfo reader; no native loading."""
import struct


def require(ok,message):
    if not ok: raise ValueError(message)


def parse(raw):
    require(isinstance(raw,bytes) and len(raw)>=64 and raw[:2]==b'MZ','DOS signature')
    pe=struct.unpack_from('<I',raw,60)[0]
    require(pe>=64 and pe+24<=len(raw) and raw[pe:pe+4]==b'PE\0\0','PE header')
    machine,count,_,_,_,optional,_=struct.unpack_from('<HHIIIHH',raw,pe+4)
    require(machine==0x8664 and 0<count<=96 and optional>=112,'PE amd64 sections')
    off=pe+24; require(off+optional+40*count<=len(raw) and struct.unpack_from('<H',raw,off)[0]==0x20b,'PE32+ optional header')
    sections=[];ranges=[];header_end=off+optional+40*count
    for n in range(count):
        p=off+optional+40*n; size,position=struct.unpack_from('<II',raw,p+16)
        flags=struct.unpack_from('<I',raw,p+36)[0]
        virtual_size,virtual_address=struct.unpack_from('<II',raw,p+8)
        image_base=struct.unpack_from('<Q',raw,off+24)[0]
        require(position<=len(raw) and size<=len(raw)-position,'PE section bounds')
        if size:
            require(position>=header_end and not any(position<end and position+size>start for start,end in ranges),'overlapping/header-backed PE section')
            ranges.append((position,position+size))
            if virtual_size and virtual_address and flags&~0x600000==0xc0000040: sections.append((raw[position:position+size],image_base+virtual_address))
    require(bool(sections),'initialized readable writable non-executable data section')
    sections=sections[:1]
    magic=b'\xff Go buildinf:'; matches=[]
    for section,address in sections:
        at=0
        while True:
            at=section.find(magic,at)
            if at<0: break
            if (address+at)%16==0: matches.append(section[at:])
            at+=1
    require(len(matches)==1,'one aligned Go buildinfo header required')
    data=matches[0]; require(len(data)>=32 and data[14]==8 and data[15]&2 and data[15]&~3==0,'inline 64-bit Go buildinfo required')
    def string(pos):
        value=0;shift=0
        for _ in range(10):
            require(pos<len(data),'truncated varint');part=data[pos];pos+=1;value|=(part&127)<<shift
            require(shift<63 or part<=1,'uint64 varint overflow')
            if part<128: break
            shift+=7
        else: raise ValueError('oversize varint')
        require(value<=len(data)-pos,'truncated buildinfo string')
        return data[pos:pos+value],pos+value
    version,p=string(32); module,p=string(p)
    # cmd/link adds 16-byte start and end sentinels around module text.
    require(len(module)>=33 and module[-17:-16]==b'\n','module framing')
    text=module[16:-16].decode('utf-8')
    version=version.decode('utf-8')
    return {'GoVersion':version,'module_text':text,'format':'PE32+ amd64 inline Go buildinfo','machine':machine,'sections':count}
