# PersiaFava batch boundary

Keep PersiaFava request IDs on its batch-specific interface, not individual shared SMS messages. Restore the existing 64-character SMS server ID limit with a guarded migration; overlong provider IDs leave the batch uncertain. Keep batch intent persistence in the existing sent SMS repository.
