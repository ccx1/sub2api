export default {
  title: 'Random drawing question bank', add: 'Add question', edit: 'Edit question', delete: 'Delete question',
  prompt: 'Complete drawing prompt', criteria: 'Manual review criteria (one per line)',
  hint: 'Administrators only. Each save publishes an immutable revision. Plans with the same original due time use the same revision. Existing custom, candy and quality questions keep their behavior. Completed generation is not a passing quality grade.',
  deleteHint: 'Delete this question? At least one question must remain.',
  review: 'Review criteria ({count})', count: '{count} questions',
  reload: 'Reload question bank', loadFailed: 'Failed to load the bank. Retry.', saveFailed: 'Failed to save the bank.',
  conflict: 'Another administrator changed the bank. Reload it before editing.', duplicate: 'Question prompts must be unique.',
  invalidPrompt: 'Use 1–32000 UTF-8 bytes without null characters or the candy question.',
  invalidCriteria: 'Use at most 16 criteria, each up to 512 UTF-8 bytes without embedded control line breaks.',
  mode: 'Drawing question source', randomMode: 'Random question from the administrator bank', customMode: 'Custom fixed question',
  roundHint: 'The original due time pins one bank revision and question for every account in that round.',
  manualHint: 'The server issues one question when starting. Parallel requests share its identity and review criteria. Start a new round after a bank update.',
  pendingQuestion: 'The question is selected when the test starts.'
}
