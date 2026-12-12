import importlib

from cloudgear import functions

router = functions.Router("aws", artifact="build/python/app.zip")
plugin = importlib.import_module("plugin")
