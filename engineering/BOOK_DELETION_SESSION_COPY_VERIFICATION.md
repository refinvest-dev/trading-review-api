# Book 삭제의 Session 업로드 임시 사본 정리

Book 삭제 때 기록한 `SESSION` 작업 한 건을 현재 취소 단계의 lease로 처리한다.
PostgreSQL의 원 요청, Account→Book 잠금, 원 Session 작업 집합과 현재 Session의 소유권을 함께 확인한다.

| 경계 | 동작 |
| --- | --- |
| 계획 Tx | 해당 Session의 Go 후보 원장이 비었는지 확인한다. 남아 있으면 5초 뒤로 재예약한다. 기존 Raw 복구 Worker가 Book tombstone으로 TTL 전에 후보를 정리한다. |
| Core 저장소 | 기존 `UPLOADS:<sessionId>`의 삭제 marker를 남기고, Core 호환 잠금 아래 전용 workspace를 정리한다. 출처가 기록되지 않은 `staging` spool과 `objects/<UPLOADS hash>`에 파일이 남아 있으면 대기한다. |
| Go 저장소 | 준비된 root의 staging·discard를 두 Raw 역할의 정확한 prefix로 확인한다. 원장 없이 남은 파일이나 스캔 중 관찰한 디렉터리 변경이 있으면 대기한다. |
| 저장 Tx | 현재 lease·version·tombstone·기한·원 Session과 후보 부재를 다시 확인한다. 해당 `SESSION` 행의 `verified_at`만 lease 반환과 같이 커밋한다. |

임시 작업공간만 제거한다. owner를 모르는 spool이나 구버전 Go가 원장 없이 남긴 파일은
인계 점검에서 근거를 확보해 정리한다. RAW 슬롯과 채택된 Object는 각각의 작업으로 처리한다.

격리 PostgreSQL과 임시 파일 루트로 후보 복구, 레거시 spool과 구버전 예약에 의한 보류,
대상 workspace 부재와 다른 Object 보존, 파일 확인 뒤 후보가 나타나는 경우의 증거 저장 거절을 검증했다.
[PostgreSQL 통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/session_copy_test.go)

준비 capability는 Core Raw root와 Go Raw root 및 그 storage ID를 받는다. 운영에서 호출하기 전에
Core와 이전 Go 업로드 프로세스의 drain, 모든 이관 파일이 포함된 mount, 권한, 후보 조회와 평면
디렉터리 스캔의 비용을 확인해야 한다. Raw 복구 Worker와 Book Worker의 운영 스케줄링은 후속이다.
`TEMPORARY_COPIES`에는 [Raw 슬롯·Artifact](BOOK_DELETION_ARTIFACT_COPY_VERIFICATION.md)와 RUN·Revision,
별도 legacy spool의 증거도 필요하다.
