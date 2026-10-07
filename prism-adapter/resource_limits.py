"""Shared configuration and final UTF-8 limits for Prism submissions."""
import os


def positive_env(name, default):
    try:
        value = int(os.environ.get(name, str(default)))
    except ValueError:
        raise ValueError(name + ' must be a positive integer') from None
    if value <= 0:
        raise ValueError(name + ' must be a positive integer')
    return value


MAX_PROMPT_BYTES = positive_env('PRISM_MAX_PROMPT_BYTES', 86000)


def validate_prompt_bytes(prompt, error, *, status=400, code='invalid_request'):
    try:
        size = len(prompt.encode('utf-8'))
    except UnicodeEncodeError:
        raise error(status, code, 'Prompt contains invalid Unicode') from None
    if size > MAX_PROMPT_BYTES:
        raise error(status, code, 'Final prompt exceeds the UTF-8 byte budget')
