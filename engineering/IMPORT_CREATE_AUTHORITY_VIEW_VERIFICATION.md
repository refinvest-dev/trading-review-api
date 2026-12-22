# CreateImportSession의 Member Tx와 커밋 후 조회

[Context ADR-091](https://github.com/refinvest-dev/context/blob/dc707952681311a914a1cc5198b8bbd9cc81f01a/docs/TRADING_REVIEW_CREATE_IMPORT_HTTP_POLICY.md)의 [명시 조립](../internal/modules/tradingrecord/importing/admission.go)은 검증된 Member와 승인 revision을 받는다. 다음 HTTP adapter가 둘을 함께 제공한다. 기존 in-process 조립은 이전 호출 계약을 유지한다.

## 실행 경계

- 선택된 조립이 PostgreSQL Tx를 열 때마다 Auth 소유 `lock_trading_import_create_member(bigint,bigint)`를 호출한다. Member의 공유 잠금을 잡은 뒤 기존 멱등 fence와 Account·Book·Session 검사를 진행한다. 차단, revision 불일치·부재, DB 실패는 안전한 오류로 전달한다. 이 함수의 운영 설치와 Go role의 실행 권한은 Core Auth가 공급한다.
- 신규 pin 준비와 ID 발급은 업무 Tx 밖에 있다. 준비 중 Member revision이 바뀌면 최종 Tx를 거절한다. Session과 완료 매핑의 쓰기 후 commit 실패만 생성 결과 미확정으로 분류한다. 선행 조회, 같은 키 재호출, 커밋 후 조회의 commit 오류는 해당 경로의 오류로 분류한다.
- 성공 후 별도 Tx에서 같은 Member revision을 확인하고 한 SQL snapshot에서 현재 Account·Book·Session과 Artifact·발행 metadata를 읽는다. Auth 차단이나 데이터 조회 실패 뒤에도 성공한 생성 commit을 유지한다. 포인터로 확정된 LedgerRevision과 공개 필드를 조립하며 raw locator·DEK는 반환 모델에서 제외한다.
- 저장된 공개 pin의 지원 형태를 검증하고 원문을 반환한다. 조회에서는 신규 승인 provider를 호출할 필요가 없다. pin 원문은 32 KiB, 저장된 발행 quality/capability는 합계 1 MiB를 읽기 상한으로 사용한다. 실제 레거시 DTO와 Core 중계의 최종 HTTP 상한 검증이 남아 있다.

## 검증과 남은 범위

격리 PostgreSQL에서 Member 잠금과 동시 쓰기 차단, 승인 revision 변경 시 되돌리기, 커밋 후 차단과 같은 키로 현재 상태 복구, 기존 형태의 pin을 가진 ACCEPTED 세션 및 raw-only 삭제 metadata 조회를 검증했다. Auth 함수는 격리 스키마의 테스트 fixture로 공급했다.

기존 키의 멱등 조회는 [Native 출처 검증](IMPORT_NATIVE_ADMISSION_VERIFICATION.md)을 거친다. 레거시 Session의 조회와 이전 Core 키의 재호출은 서로 다른 수용 범위다. 실제 legacy inventory와 원 fingerprint·pin proof별 command 읽기 경로, Core Auth SQL/role, Go 내부 HTTP profile·DTO/오류 매핑, Core 중계 및 실제 E2E가 남아 있다.
