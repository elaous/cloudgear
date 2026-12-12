import builtins
import gc
import inspect
import operator
import os
import os.path as osp
import posixpath
import shutil
import subprocess
import sys
from os import path

from cloudgear import functions

try:
    import json
except ImportError:
    import simplejson as json

router = functions.Router("aws", artifact="build/python/app.zip")


class Session:
    def __enter__(self):
        return os.environ["ENTER_VAR"]

    def __exit__(self, *exc):
        return None

    def __str__(self):
        return os.environ["STR_VAR"]

    def __del__(self):
        os.environ.get("DEL_VAR")

    def __getitem__(self, key):
        return os.environ["GETITEM_VAR"]


def annotated(value: os.environ.get("ANNOTATION_VAR") = None):
    return value


def alias():
    return os


def argument():
    return annotated(os)


def modules():
    return sys.modules["os"]


def namespace():
    return os.__dict__


def lookup():
    return builtins.getattr(os, "environ")


def getter():
    return operator.attrgetter("environ")


def shadowed():
    os = os
    return json


def submodules():
    os.path.os.environ["A"]
    os.sys.modules["os"]
    os.path.sys.modules
    osp.os.environ
    path.os.environ
    subprocess.os
    shutil.os
    posixpath.os


def namespaces():
    os.path.__dict__["os"]
    os.path.__builtins__
    os.path.join.__globals__["os"]
    alias.__globals__["os"]
    Session.__dict__
    inspect.getmodule(alias)
    gc.get_objects()


def harmless():
    return os.__name__, os.__file__, sys.__stdout__, os.path.join("a", "b")


@router.url("GET", "/x", name="x")
def handler(event, context):
    alias()
    argument()
    modules()
    namespace()
    lookup()
    getter()
    shadowed()
    submodules()
    namespaces()
    harmless()
    with Session() as session:
        str(session)
    return None


handler = router.lambda_handler()
