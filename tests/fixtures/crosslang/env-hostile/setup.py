import os

import acme_ext  # noqa: F401
from cloudgear import functions
from internal import initenv  # noqa: F401

router = functions.Router("aws", artifact="build/python/app.zip")


class Server:
    def __init__(self):
        self.callback = None

    def serve(self):
        return os.environ["METHOD_VALUE_VAR"]


server = Server()


@router.url("GET", "/x", name="GET /x")
def handler_x(event, context):
    use(server.serve)
    os.environ.get("GET_VAR")
    dict(os.environ)
    acme_ext.do()
    server.callback()
    return None


def use(fn):
    return fn


handler = router.lambda_handler()
