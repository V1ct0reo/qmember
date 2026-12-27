"""Qmember's optional processing service (ADR 0026 §5, ADR 0027).

Stateless: it gets a picture or a text, runs a model on it and answers. It keeps no data, knows
no accounts and never logs what it was sent. The qmember server decides what is processed.
"""

__version__ = "0.1.0"
