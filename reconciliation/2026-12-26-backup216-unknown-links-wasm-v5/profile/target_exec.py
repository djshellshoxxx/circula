"""Target-only JS/WASM exec shim. No subprocess or process-group changes."""
import os
from pathlib import Path
import sys


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def target_environment(source):
    result = dict(source)
    result['GOMAXPROCS'] = '1'
    return result


def main(arguments):
    require(len(arguments) >= 4 and arguments[0] == '--runner' and arguments[2] == '--',
            'explicit SDK runner and target arguments required')
    runner = Path(arguments[1])
    require(runner.is_absolute() and runner.resolve(strict=True) == runner and
            runner.name == 'go_js_wasm_exec' and runner.parent.name == 'wasm' and runner.parent.parent.name == 'lib' and
            runner.is_file() and not runner.is_symlink() and os.access(runner, os.X_OK),
            'bound absolute regular executable SDK lib/wasm/go_js_wasm_exec required')
    # Copy the host environment and change only this target process value.
    # execve keeps the existing session/process group and replaces this shim.
    return os.execve(str(runner), [str(runner), *arguments[3:]], target_environment(os.environ))


if __name__ == '__main__':
    main(sys.argv[1:])
