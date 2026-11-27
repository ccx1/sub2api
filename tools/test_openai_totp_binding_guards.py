"""Bound credentials never fall back to a factor-unaware login engine."""
from pathlib import Path
from types import SimpleNamespace
import tempfile
import unittest
from unittest.mock import Mock, patch

from tools import openai_oauth_reauth_worker as worker
from tools import openai_totp_rotation as rotation


class BindingGuards(unittest.TestCase):
    def test_session_studio_rejects_bound_credentials_before_network(self):
        with patch.object(worker, 'process_session_studio_claim') as delegate:
            with self.assertRaisesRegex(worker.WorkerError, 'factor_binding_runtime_required'):
                worker.process_password_claim(Mock(), {'engine': 'session_studio', 'totp_factor_id': 'F2'})
            delegate.assert_not_called()

    def test_legacy_unbound_session_studio_still_delegates(self):
        claim = {'engine': 'session_studio'}
        api = Mock()
        with patch.object(worker, 'process_session_studio_claim') as delegate:
            worker.process_password_claim(api, claim)
            delegate.assert_called_once_with(api, claim)

    def test_bound_web_login_rejects_old_runtime_before_subprocess(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / 'src').mkdir()
            (root / 'src/protocol-login.mjs').write_text('// old protocol')
            with patch.object(rotation.subprocess, 'run') as child:
                with self.assertRaisesRegex(rotation.RotationError, 'factor_binding_unconfirmed'):
                    rotation.login_web(SimpleNamespace(tosub2_root=root), {'totp_factor_id': 'F2'}, 'JBSWY3DPEHPK3PXP')
                child.assert_not_called()


if __name__ == '__main__':
    unittest.main()
