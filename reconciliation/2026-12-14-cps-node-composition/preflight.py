import json
from pathlib import Path
from reference import strict_json
from controller_math_schema_qualification import preflight as math_preflight,validator
from controller_decision_qualification import preflight as decision_preflight
r=Path(__file__).resolve().parent/'source'
math_preflight(strict_json((r/'controller-math.json').read_bytes()),validator('controller-math.schema.json'))
tables=decision_preflight(strict_json((r/'controller-decisions.json').read_bytes()))
assert len(tables)==6
print(json.dumps({'math_preflight':True,'decision_preflight':True,'decision_tables':6}))
