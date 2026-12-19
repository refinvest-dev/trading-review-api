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


## RAW_KEYS와 완료

`VerifyRawKeys`는 `RAW_OBJECTS`와 모든 원본 부재 증거가 유효하고 같은 locator를 쓰는 다른 Artifact 행·업로드 후보가 없을 때만
한 Tx에서 보존된 Artifact 행을 `DELETED`로 전이한다. Core의 기존 전이와 같이 `object_key`·`wrapped_dek`·`key_version`·
`filename`을 비우고 `deleted_at`을 기록하며 행과 session·role 관계는 남긴다. 같은 Tx에서 읽기 grant를 제거하고
`RAW_KEYS`와 lease 반환을 저장한다. 체크포인트 저장이 실패하면 행·grant·lease가 함께 롤백된다.

`Complete`는 네 체크포인트의 시각 순서, 고정 작업 수, 보존된 `DELETED` 행의 키·locator 부재, grant·후보 부재를
다시 대조한 뒤 `COMPLETED`·`completed_at`·완료 시각 기준 720시간 backup 예정일을 저장하고 lease를 반환한다.
증거가 아직 없으면 lease를 유지한 채 `false`를 반환하고, 어긋나면 정합성 오류다. 원 요청·count·tombstone·작업 집합은 보존한다.

[통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_artifact_keys_test.go)는 전이 결과와
같은 Session의 다른 Artifact 보존, 재선점 뒤 멱등 확인, 원본 부재 전의 대기, 체크포인트 롤백과 재시도,
완료 뒤 늦게 생긴 grant의 거절, 완료된 요청이 다시 선점되지 않는 것을 검증한다.

## ImportSession 삭제와 겹치는 원본

원본 계획은 같은 Artifact·Session·역할을 캡처한 같은 owner의 `IMPORT_SESSION_SUBTREE`·`IMPORT_SUBTREE` 요청을
Book·Account처럼 경쟁 claim으로 보지 않는다.
[통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_session_overlap_test.go)는 Raw-only 접수 뒤
Session이 차단되고 generation이 늘어난 상태에서 두 scope 모두 `COMPLETED`까지 가는 것을 확인한다. 수정 전에는 객체
단계에서 대기했다. Session 요청은 합성 행이며 Go의 Session 삭제 접수·Worker와 그 대기는 구현 전이다.

외부 키 저장소·Object 버전, Worker Main, 상위 삭제의 증거 소비, 실제 mount·권한, Core 중계와 운영 수용은 후속이다.
