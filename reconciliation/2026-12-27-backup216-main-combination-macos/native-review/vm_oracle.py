"""Passive source-identical vm_stat text parser; never launches a query."""
import re
from source_helpers import require
def parse_vm_stat(raw):
    """Free+inactive page-count heuristic; not MemAvailable or immediate availability."""
    require(type(raw) is bytes and len(raw)<=65536,'bounded vm_stat bytes required')
    text = raw.decode('ascii', errors='strict')
    headers = re.findall(r'^Mach Virtual Memory Statistics: \(page size of ([1-9][0-9]*) bytes\)', text, re.M)
    require(len(headers) == 1, 'vm_stat page-size header absent/duplicated')
    counts = {}
    for label in ('Pages free', 'Pages inactive'):
        matches = re.findall(r'^' + label + r':\s+([0-9]+)\.\s*$', text, re.M)
        require(len(matches) == 1, 'vm_stat count absent/duplicated: ' + label)
        counts[label] = int(matches[0])
    page_size = int(headers[0])
    require(page_size in (4096, 16384), 'unsupported native page size')
    return {'memory': (counts['Pages free'] + counts['Pages inactive']) * page_size,
            'page_size': page_size, 'page_counts': counts,
            'memory_metric': 'free+inactive page-count heuristic; not MemAvailable, immediate availability, or reservation'}
