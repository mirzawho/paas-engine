.PHONY: help check

help:
	@printf '%s\n' 'make help  Show available commands.' \
		'make check Validate documentation, installer, generated files and API behavior.'

check:
	python3 scripts/check-docs.py
	python3 scripts/release/verify-s02.py
	python3 -B scripts/test-dev-tools.py
	$(MAKE) -C modules/operator check
