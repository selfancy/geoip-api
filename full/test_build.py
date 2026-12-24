"""Small synthetic GeoNames fixtures for the offline builder."""

import sqlite3
import unittest
from contextlib import closing
from pathlib import Path
from tempfile import TemporaryDirectory
from zipfile import ZipFile

if __package__:
    from .build import build
else:
    from build import build


class CatalogTest(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.folder = Path(tmp.name)
        self.output = self.folder / 'catalog.db'
        (self.folder / 'countryInfo.txt').write_text(
            '# header\nCN\tCHN\t156\tCH\tChina\tBeijing\t1\t2\tAS\t.cn\tCNY\tYuan\t86\t\t\tzh-CN\t1\t\t\n'
            'US\tUSA\t840\tUS\tUnited States\tWashington\t1\t2\tNA\t.us\tUSD\tDollar\t1\t\t\ten-US\t2\t\t\n')
        (self.folder / 'admin1CodesASCII.txt').write_text(
            'CN.23\tShanghai\tShanghai\t3\nUS.CA\tCalifornia\tCalifornia\t4\nUS.XX\tOhio\tOhio\t5\n'
            'US.OH\tAnother region\tAnother region\t7\n')
        (self.folder / 'region.tsv').write_text('5\tOH\n')
        (self.folder / 'asn.tsv').write_text('15169\tGoogle LLC\n')
        self.archive('cities1000', '6\tShanghai\tShanghai\t\t31.2\t121.4\tP\tPPLA\tCN\t\t23\t\t\t\t2000\t\t\tAsia/Shanghai\t2020-01-01\n')
        self.archive('alternateNamesV2',
                     '1\t6\tzh\tOther\t\t\t\t\t\t\n'
                     '2\t6\tzh\t\u4e0a\u6d77\t1\t\t\t\t\t\n'
                     '3\t6\ten\tHistorical\t1\t\t\t1\t\t\n'
                     '4\t6\tpt\tXangai\t1\t\t\t\t\t\n'
                     '5\t6\tja\tLocal\t\t\t1\t\t\t\n'
                     '6\t99\tde\tIgnored\t1\t\t\t\t\t\n')
        self.archive('allCountries', 'US\t00123\tTown\tOhio\tXX\t\t\t\t\t0\t0\t4\n')

    def archive(self, name, content):
        with ZipFile(self.folder / (name + '.zip'), 'w') as archive:
            archive.writestr(name + '.txt', content)

    def test_catalog(self):
        build(self.folder, self.output)
        with closing(sqlite3.connect(self.output)) as db:
            def rows(sql):
                return db.execute(sql).fetchall()

            self.assertEqual(rows('SELECT code,region_code FROM places ORDER BY id'),
                             [('CN', ''), ('US', ''), ('SH', 'SH'), ('CA', 'CA'), ('OH', 'OH'), ('6', 'SH'), ('GN-OH', 'GN-OH')])
            self.assertEqual(rows('SELECT phone_code FROM places WHERE id=1'), [('+86',)])
            self.assertEqual(rows('SELECT lang,name FROM names WHERE place_id=6 ORDER BY lang'),
                             [('en', 'Shanghai'), ('pt-BR', 'Xangai'), ('zh-CN', '\u4e0a\u6d77')])
            self.assertEqual(rows("SELECT place_id FROM names JOIN names_fts ON names.rowid=names_fts.rowid WHERE names_fts MATCH 'hang' ORDER BY place_id"), [(3,), (6,)])
            self.assertEqual(rows('SELECT id FROM spatial WHERE min_lat<=31.2 AND max_lat>=31.2'), [(6,)])
            self.assertEqual(rows('SELECT post_code,region_code,latitude FROM postal'), [('00123', 'OH', 0)])
            self.assertEqual(rows('SELECT * FROM asns'), [(15169, 'Google LLC')])

    def test_invalid_input_preserves_previous_catalog(self):
        self.output.write_bytes(b'previous')
        (self.folder / 'asn.tsv').write_text('')
        with self.assertRaisesRegex(ValueError, 'asns'):
            build(self.folder, self.output)
        self.assertEqual(self.output.read_bytes(), b'previous')


if __name__ == '__main__':
    unittest.main()
