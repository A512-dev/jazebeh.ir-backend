# Campaign report and invoice review fixes

- Automatic invoice creation uses available numbers even at the BIGINT ceiling. Ordinary content edits proceed independently of number allocation.
- Migration 0196 marks cached invoice PDF renders for cleanup. Its scope includes current renders because historical metadata does not record whether migration 0187 changed the printed number. The next download regenerates the PDF.
- SMS shutdown cancels and joins its workers. The query logger drains queued entries and tolerates late submissions and repeated closes.
- Automatic Smart Targeting selection accepts the bundle table filters. Persona-fit scores break primary metric ties in descending order.
- Admin bundle reads retain the campaign ownership check and work for deactivated accounts. Each admin report documents its own response shape and parameters.
- Admin receipt pagination exposes offset navigation for unaligned legacy requests and computes page totals without addition overflow.
