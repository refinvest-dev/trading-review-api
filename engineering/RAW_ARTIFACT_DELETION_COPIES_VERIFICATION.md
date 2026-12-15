# Raw-only 삭제의 TEMPORARY_COPIES 증거 저장 검증

[Raw-only 실행 Store](RAW_ARTIFACT_DELETION_EXECUTION_VERIFICATION.md)에 접수 때 고정한 임시 사본 목록의
계획·결과 저장과 `TEMPORARY_COPIES` 체크포인트를 [격리 실행 진입점](../internal/modules/tradingrecord/raw_artifact_deletion.go)으로 연결했다.
각 단계는 별도 PostgreSQL Tx이며 결과를 저장하는 Tx가 lease를 반환한다.

| 단계 | 판정 |
|---|---|
| 계획 | `CANCELLING_JOBS`의 현재 lease에서 원 요청·부모 관계·고정 작업을 다시 확인한다. 잘못된 대기 행이 있으면 정합성 오류이고, 그렇지 않으면 선행 증거가 충족된 사본 하나만 반환한다. |
| 선행 증거 | `RAW_SLOT`과 `ARTIFACT`는 대상 artifact의 Go 업로드 후보가 없어야 한다. `ARTIFACT`는 같은 역할의 `RAW_SLOT` 부재도 필요하다. `RUN`은 그 Run의 모든 Compute 부재 증거가 필요하다. 어떤 source locator가 해당 namespace를 가리키면 거절한다. |
| 결과 | 계획과 같은 사본만 받는다. 부재는 DB 검증 시각과 lease 반환을 함께 저장하고 `PENDING`은 5초 뒤로 재시도한다. 다른 대상이나 반환된 lease의 결과는 거절한다. |
| 체크포인트 | 고정 목록이 Raw 슬롯 1개·artifact 1개·영향받은 Run마다 1개와 정확히 같고 모든 시각이 요청 구간 안일 때만 저장한다. 미해결 legacy 입력·남은 업로드 후보는 보류한다. 저장 실패는 lease 반환과 함께 롤백한다. |

[통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_artifact_copies_test.go)는
선행 증거 순서, 후보 대기, 거절·재시도, 집합 누락·추가·미래 시각·미해결 입력, 체크포인트 롤백을 검증한다.

## 파일 정리 연결

[`PrepareRawArtifactCopies`](../internal/modules/tradingrecord/raw_artifact_deletion.go)는 한 번의 호출에서 사본 하나를
계획 Tx → Tx 밖 파일 정리 → 결과 Tx 순서로 처리하고, 처리할 사본이 없으면 체크포인트를 확인한다.
파일 정리는 시간 제한을 계획의 lease·원 삭제 기한 중 빠른 시각에 맞춘다. 기존 Book 삭제의 fenced adapter
(Run workspace, Core 호환 잠금의 `RAW:<세션>:<역할>`·`ARTIFACT:<ID>`와 Go 발행 중 파일)를 재사용하며 검증된 부재만 저장한다.
adapter가 대기를 반환하거나 알 수 없는 결과면 부재로 기록하지 않는다.

테스트는 임시 Core·Go·Run root에서 대상 Raw 슬롯·artifact namespace·Run 사본만 제거하고 같은 Session의 다른 역할 슬롯과
다른 Run 사본은 보존하며, Compute 부재 전에는 Run 사본을 정리하지 않는 순서를 확인한다.

`RAW_OBJECTS`·`RAW_KEYS`, 최종 완료, 상위 삭제의 증거 소비, Worker Main, 실제 mount·권한, Core 중계와 운영 수용은 후속이다.
