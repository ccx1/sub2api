import copy
import tempfile
import time
import unittest
from types import SimpleNamespace
from unittest import mock

import multiplex_browser
import resource_limits
from test_server import adapter
from test_tool_bridge import FUNCTION, ToolBridge, request


class PromptLimitsTests(unittest.TestCase):
    def test_detailed_summary_is_optional_and_does_not_create_reasoning(self):
        for model in adapter.MODELS:
            prompt, _ = adapter.parse_prompt({'model': model, 'input': 'hi',
                                             'reasoning': {'summary': 'detailed'}})
            self.assertEqual(prompt, '[user]\nhi')
            response = adapter.response_payload('fixture', 'answer', model)
            self.assertFalse(any(x['type'] == 'reasoning' for x in response['output']))
            self.assertNotIn('summary', response['reasoning'])
        bridge = ToolBridge(request(reasoning={'summary': 'detailed'}), adapter)
        self.assertIn('BEGIN_CLIENT_HISTORY', bridge.prompt)

    def test_multibyte_limit_exact_boundary_and_existing_character_limit(self):
        with mock.patch.object(resource_limits, 'MAX_PROMPT_BYTES', 10):
            self.assertEqual(adapter.parse_prompt({'model': adapter.MODEL, 'input': '你'})[0], '[user]\n你')
            with self.assertRaises(adapter.AdapterError):
                adapter.parse_prompt({'model': adapter.MODEL, 'input': '你好'})
        with mock.patch.object(resource_limits, 'MAX_PROMPT_BYTES', 999999):
            with self.assertRaises(adapter.AdapterError):
                adapter.parse_prompt({'model': adapter.MODEL, 'input': 'a' * 32000})
        with self.assertRaises(adapter.AdapterError):
            adapter.parse_prompt({'model': adapter.MODEL, 'input': '\ud800'})

    def test_final_tool_catalog_and_history_share_byte_budget(self):
        payload = request()
        bridge = ToolBridge(payload, adapter)
        size = len(bridge.prompt.encode('utf-8'))
        with mock.patch.object(resource_limits, 'MAX_PROMPT_BYTES', size):
            self.assertEqual(len(ToolBridge(payload, adapter).prompt.encode()), size)
        with mock.patch.object(resource_limits, 'MAX_PROMPT_BYTES', size - 1):
            with self.assertRaises(adapter.AdapterError) as raised:
                ToolBridge(payload, adapter)
            self.assertEqual(raised.exception.code, 'tool_request_too_large')
        tool = copy.deepcopy(FUNCTION)
        tool['description'] = '图' * 30000
        with self.assertRaises(adapter.AdapterError) as raised:
            ToolBridge(request(tools=[tool]), adapter)
        self.assertEqual(raised.exception.code, 'tool_request_too_large')

    def test_invalid_config_is_rejected(self):
        for value in ('0', '-1', '1.5', 'abc', ''):
            with mock.patch.dict('os.environ', {'PRISM_MAX_PROMPT_BYTES': value}):
                with self.assertRaises(ValueError):
                    resource_limits.positive_env('PRISM_MAX_PROMPT_BYTES', 86000)

    def test_images_remain_rejected_without_fetch_or_text_substitution(self):
        content = [{'type': 'input_text', 'text': 'Describe this'},
                   {'type': 'input_image', 'image_url': 'http://127.0.0.1/private'}]
        with mock.patch('image_inputs.resolve') as resolve:
            with self.assertRaises(adapter.AdapterError) as plain:
                adapter.parse_prompt({'model': adapter.MODEL, 'input': [{'role': 'user', 'content': content}]})
            self.assertEqual(plain.exception.code, 'unsupported_input')
            with self.assertRaises(adapter.AdapterError):
                ToolBridge(request(input=[{'role': 'user', 'content': content}]), adapter)
            resolve.assert_not_called()


class MemoryLimitsTests(unittest.IsolatedAsyncioTestCase):
    async def test_default_and_configured_threshold_for_admission_and_idle_recycle(self):
        with tempfile.TemporaryDirectory() as directory:
            with mock.patch.dict('os.environ', {}, clear=True):
                engine = multiplex_browser.MultiplexBrowser(adapter.State(directory), '', adapter)
            self.assertEqual(engine.memory_limit_bytes, 750 * 1024 * 1024)
            with mock.patch.dict('os.environ', {'PRISM_ADAPTER_MEMORY_LIMIT_MIB': '900'}):
                engine = multiplex_browser.MultiplexBrowser(adapter.State(directory), '', adapter)
            engine.memory_wait_seconds = 0
            engine.observe = mock.Mock()
            actor = SimpleNamespace(refs=0, created=time.monotonic(), used=time.monotonic(), close=mock.AsyncMock())
            busy = SimpleNamespace(refs=1, created=actor.created, used=actor.used, close=mock.AsyncMock())
            engine.actors = {'idle': actor, 'busy': busy}
            with mock.patch.object(multiplex_browser, 'cgroup_memory_bytes', return_value=engine.memory_limit_bytes - 1):
                await engine.wait_for_memory(actor, None)
                await engine.prune()
                self.assertEqual(len(engine.actors), 2)
            with mock.patch.object(multiplex_browser, 'cgroup_memory_bytes', return_value=engine.memory_limit_bytes):
                with self.assertRaises(adapter.AdapterError) as raised:
                    await engine.wait_for_memory(actor, None)
                self.assertEqual(raised.exception.code, 'resource_pressure')
                await engine.prune()
                self.assertEqual(list(engine.actors), ['busy'])
                actor.close.assert_awaited_once()
                busy.close.assert_not_awaited()

    async def test_memory_limit_rejects_invalid_configuration(self):
        for value in ('0', '-1', '1.5', 'abc', ''):
            with mock.patch.dict('os.environ', {'PRISM_ADAPTER_MEMORY_LIMIT_MIB': value}):
                with self.assertRaises(ValueError):
                    multiplex_browser.MultiplexBrowser(None, '', adapter)


if __name__ == '__main__':
    unittest.main()
