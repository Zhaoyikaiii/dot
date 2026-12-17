"""Close text tabs without prompting, including the native X button.

Scratch mode also hides the native unsaved-change indicator.
Explicit Save/Save As remains available; automatic saving is disabled separately.
"""

import sublime
import sublime_plugin


_SETTING = "discard_changes_on_tab_close"
_OWNED = "discard_changes_on_tab_close_managed"
_managed_buffers = set()


def _apply(view):
    if not view.is_valid() or view.element() is not None:
        return
    enabled = sublime.load_settings("Preferences.sublime-settings").get(_SETTING, False)
    owned = view.settings().get(_OWNED, False) or view.buffer_id() in _managed_buffers
    if enabled:
        # Leave existing plugin-owned scratch buffers alone.
        if owned or not view.is_scratch():
            _managed_buffers.add(view.buffer_id())
            view.settings().set(_OWNED, True)
            view.set_scratch(True)
    elif owned:
        view.set_scratch(False)
        view.settings().erase(_OWNED)


def _refresh():
    for window in sublime.windows():
        for view in window.views():
            _apply(view)
    if not sublime.load_settings("Preferences.sublime-settings").get(_SETTING, False):
        _managed_buffers.clear()


def plugin_loaded():
    sublime.load_settings("Preferences.sublime-settings").add_on_change(_SETTING, _refresh)
    _refresh()


def plugin_unloaded():
    sublime.load_settings("Preferences.sublime-settings").clear_on_change(_SETTING)
    for window in sublime.windows():
        for view in window.views():
            if view.settings().get(_OWNED, False) or view.buffer_id() in _managed_buffers:
                view.set_scratch(False)
                view.settings().erase(_OWNED)
    _managed_buffers.clear()


class DiscardChangesOnTabCloseListener(sublime_plugin.EventListener):
    def on_new(self, view):
        _apply(view)

    def on_load(self, view):
        _apply(view)

    def on_clone(self, view):
        _apply(view)

    def on_activated(self, view):
        _apply(view)

    def on_modified(self, view):
        _apply(view)

    def on_post_save(self, view):
        _apply(view)
