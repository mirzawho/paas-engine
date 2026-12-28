.PHONY: help check

help:
	@printf '%s\n' 'make help  Show available commands.' \
		'make check Validate documentation, generated files and API behavior.'

check:
	python3 scripts/check-docs.py
	$(MAKE) -C modules/operator check
