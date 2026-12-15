# Raw-only 삭제의 객체 단계와 RAW_OBJECTS 검증

[임시 사본 증거](RAW_ARTIFACT_DELETION_COPIES_VERIFICATION.md) 뒤의 단계를
[격리 실행 진입점](../internal/modules/tradingrecord/raw_artifact_deletion.go)에 연결했다.
각 단계는 별도 PostgreSQL Tx이며 결과를 저장하는 Tx가 lease를 반환한다.

| 단계 | 판정 |
|---|---|
| `PURGING_PRIMARY` 진입 | `COMPUTE_RUNTIME`·`TEMPORARY_COPIES`가 모두 유효 시각으로 있고 미해결 legacy 범위가 없을 때만 전이한다. Raw-only는 primary 행이 없어 체크포인트를 만들지 않는다. |
| `PURGING_OBJECTS` 진입 | 원 요청·tombstone과 보존된 Artifact 행이 `DELETION_PENDING`이며 접수 때 고정한 locator와 같은지 다시 확인한다. |
| 전이 재호출 | 같은 token으로 이미 커밋된 다음 version을 복구한다. 다른 단계나 version은 거절한다. |
| 원본 계획 | 같은 Artifact 행만 locator를 가져야 한다. 다른 Artifact 행·업로드 후보·다른 요청의 작업이 대소문자 별칭 포함 같은 locator를 쓰면 대기한다. |
| 결과 | 계획과 같은 원본만 받는다. 부재는 lease 반환과 함께 저장하고 `PENDING`은 5초 뒤 재시도한다. 미해결 요청의 부재는 거절한다. |
| `RAW_OBJECTS` | 고정된 작업 수와 모든 부재 시각이 유효할 때 체크포인트와 lease 반환을 함께 저장한다. |

Book 삭제와 달리 Artifact 행은 이 단계에서 지우지 않는다. 원본 부재 증거는 보존된 행의 locator에 결속한다.
[통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_artifact_objects_test.go)는
증거 없는 전이 거절, 전이 복구, 임시 Core·Go root에서 대상 locator만 제거하고 같은 root의 다른 원본은 보존,
다른 Artifact와 겹치는 locator의 대기, 다른 대상의 결과 거절, 미확인 locator의 보류를 검증한다.
실제 파일 정리는 Book 삭제와 같은 fenced adapter를 재사용한다.

`RAW_KEYS`(key·locator·grant 제거와 `DELETED` 전이)와 최종 `COMPLETED`, 상위 삭제의 증거 소비, Worker Main,
실제 mount·권한, Core 중계와 운영 수용은 후속이다.
