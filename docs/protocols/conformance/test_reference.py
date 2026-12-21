import unittest
from reference import reward, strict_json, check_model

class ReferenceTests(unittest.TestCase):
    def test_reward(self):
        i=dict(base="1000",weight_bp=11000,privacy_bp=12500,quality_bp=8000,member_remaining="5000",category_remaining="5000",budget_remaining="700")
        self.assertEqual(reward(i),dict(uncapped="1100",amount="700",binding="budget"))
    def test_duplicate(self):
        with self.assertRaises(ValueError): strict_json(b'{"a":1,"a":2}')
    def test_nonfinite(self):
        with self.assertRaises(ValueError): strict_json(b'{"a":NaN}')
    def test_dangling(self):
        with self.assertRaises(ValueError): check_model(dict(states=["a"],initial="a",terminal=[],transitions=[dict(from_="a",event="x",to="b")]))
    def test_range(self):
        i=dict(base="9223372036854775808",weight_bp=10000,privacy_bp=10000,quality_bp=10000,member_remaining="0",category_remaining="0",budget_remaining="0")
        with self.assertRaises(ValueError): reward(i)
if __name__ == "__main__": unittest.main()
