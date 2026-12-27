"""Independent synthetic PE parser regressions; bytes never execute."""
import importlib.util
import os
from pathlib import Path
import struct
import unittest

PATH = Path(os.environ['CIRCULA_REVIEW_WRITER']) / 'pe_buildinfo.py'
spec = importlib.util.spec_from_file_location('reviewed_pe_buildinfo', PATH)
PE = importlib.util.module_from_spec(spec)
spec.loader.exec_module(PE)


def varint(number):
    result = bytearray()
    while number >= 128:
        result.append((number & 127) | 128)
        number >>= 7
    result.append(number)
    return bytes(result)


def fixture():
    text = b'path\tgithub.com/djshellshoxxx/circula/cmd/circula.test\n'
    version = b'go1.26.12'
    # Real Go sentinels are binary too; UTF-8 belongs only to the interior text.
    framed = b'\xff\x80' * 8 + text + b'\xfe\x81' * 8
    info = b'\xff Go buildinf:' + b'\x08\x02' + b'\0' * 16
    info += varint(len(version)) + version + varint(len(framed)) + framed
    raw = bytearray(1024)
    raw[:2] = b'MZ'
    struct.pack_into('<I', raw, 60, 128)
    raw[128:132] = b'PE\0\0'
    struct.pack_into('<HHIIIHH', raw, 132, 0x8664, 1, 0, 0, 0, 240, 0x22)
    struct.pack_into('<H', raw, 152, 0x20b)
    struct.pack_into('<Q', raw, 176, 0x140000000)
    struct.pack_into('<II', raw, 184, 4096, 512)
    struct.pack_into('<II', raw, 208, 0x3000, 512)
    section = 392
    raw[section:section+8] = b'.data\0\0\0'
    struct.pack_into('<IIII', raw, section+8, len(info), 0x2000, 512, 512)
    struct.pack_into('<I', raw, section+36, 0xc0000040)
    raw[512:512+len(info)] = info
    return bytes(raw), text.decode()


class PassivePE(unittest.TestCase):
    def test_binary_sentinels_are_stripped_before_utf8(self):
        raw, text = fixture()
        result = PE.parse(raw)
        self.assertEqual(result['GoVersion'], 'go1.26.12')
        self.assertEqual(result['module_text'], text)

    def test_truncation_and_wrong_arch_are_rejected(self):
        raw, _ = fixture()
        for data in (raw[:63], raw[:450], raw[:700], b'ELF' + raw[3:]):
            with self.subTest(length=len(data)):
                with self.assertRaises((ValueError, UnicodeDecodeError)):
                    PE.parse(data)
        modified = bytearray(raw)
        struct.pack_into('<H', modified, 132, 0x14c)
        with self.assertRaises(ValueError):
            PE.parse(bytes(modified))

    def test_data_section_headers_and_inline_lengths_are_strict(self):
        original, _ = fixture()
        variants = {}
        for label, offset, value in (
                ('executable_data', 392+36, 0xe0000040),
                ('out_of_file_raw_range', 392+20, 900),
                ('header_backed_section', 392+20, 64),
                ('zero_virtual_address', 392+12, 0),
                ('wrong_data_characteristics', 392+36, 0xc00000c0)):
            changed = bytearray(original)
            struct.pack_into('<I', changed, offset, value)
            variants[label] = changed
        changed = bytearray(original)
        changed[544:554] = b'\x80' * 9 + b'\x02'
        variants['uint64_overflow_length'] = changed
        changed = bytearray(original)
        changed[800:814] = b'\xff Go buildinf:'
        variants['duplicate_aligned_header'] = changed
        changed = bytearray(original)
        newline = changed.index(b'.test\n') + len(b'.test')
        changed[newline] = 0
        variants['bad_module_framing'] = changed
        for name, raw in variants.items():
            with self.subTest(case=name), self.assertRaises((ValueError, UnicodeDecodeError)):
                PE.parse(bytes(raw))
