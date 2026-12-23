import argparse
import unittest
from unittest import mock

import export_sms_campaign_provider_statuses as export
import report_sms_campaign_statistics as report


class ReportSMSCampaignStatisticsTests(unittest.TestCase):
    def test_message_selection_includes_completed_results_and_sent_rows(self):
        class Cursor:
            def __init__(self):
                self.queries = []

            def execute(self, query, params):
                self.queries.append((query, params))

            def fetchall(self):
                if len(self.queries) == 1:
                    return [(7, 42, "payamsms", None, None, "done", "done", "payamsms", None, None)]
                return [(42, "done", "payamsms", None, None), (42, "other", "payamsms", None, None)]

        cursor = Cursor()
        messages = export.fetch_messages(cursor, 123, True)
        self.assertIn("FROM sms_status_results AS r", cursor.queries[0][0])
        self.assertEqual({m.tracking_id for m in messages}, {"done", "other"})
        self.assertEqual(next(m for m in messages if m.tracking_id == "done").job_ids, {7})
        self.assertEqual(next(m for m in messages if m.tracking_id == "other").source, "sent_sms_without_status_job")

    def test_persiafava_status_lookup_and_mapping(self):
        session = mock.Mock()
        session.post.return_value.status_code = 200
        session.post.return_value.json.return_value = {"result": True, "list": {"id-a": "1", "id-b": "5", "unrequested": "1"}}
        with mock.patch.dict("os.environ", {"PERSIAFAVA_SMS_API_KEY": "test-key"}):
            results = export.persiafava_statuses(session, ["id-a", "id-b"], 5, 0)
        self.assertEqual(set(results), {"id-a", "id-b"})
        self.assertFalse(session.post.call_args.kwargs["allow_redirects"])
        rows, missing, _, unsupported = report.fresh_status_rows([
            export.Message(1, "track-a", "persiafava", "id-a"),
            export.Message(1, "track-b", "persiafava", "id-b"),
        ], {"persiafava": results})
        self.assertEqual((missing, unsupported), (0, {}))
        self.assertEqual(rows[0]["delivered_parts"], 1)
        self.assertEqual(rows[1]["undelivered_parts"], 1)

    def test_provider_request_delay_targets_requested_rate(self):
        args = argparse.Namespace(requests_per_second=10.0, request_delay=0.0)
        self.assertEqual(report.provider_request_delay(args), 0.1)

        args.request_delay = 0.5
        self.assertEqual(report.provider_request_delay(args), 0.5)

    def test_aggregate_matches_scheduler_shape(self):
        stats = report.aggregate(
            [
                {"total_parts": 1, "delivered_parts": 1, "undelivered_parts": 0, "unknown_parts": 0},
                {"total_parts": 1, "delivered_parts": 0, "undelivered_parts": 0, "unknown_parts": 1},
                {"total_parts": 0, "delivered_parts": 0, "undelivered_parts": 0, "unknown_parts": 0},
            ]
        )
        self.assertEqual(stats["aggregatedTotalRecords"], 3)
        self.assertEqual(stats["aggregatedTotalSent"], 1)
        self.assertEqual(stats["aggregatedTotalParts"], 2)
        self.assertEqual(stats["aggregatedTotalDeliveredParts"], 1)
        self.assertEqual(stats["aggregatedTotalUnKnownParts"], 1)


if __name__ == "__main__":
    unittest.main()
