# Import Artifact 업로드의 Member 잠금 검증

[Context ADR-095](https://github.com/refinvest-dev/context/blob/7763432eb8d87cd944ed52d6998b9b5948caae85/docs/TRADING_REVIEW_IMPORT_ARTIFACT_UPLOAD_POLICY.md)의
Go 로컬 업로드 경로에 승인 Member revision을 연결했다. 기존 [로컬 저장과 복구](../docs/design/importing-storage/artifacts-publication-and-ack.md#로컬-artifact-업로드의-격리-구현)의
암호화·멱등 fingerprint·후보 유지 정책을 사용한다.

## 트랜잭션 경계

1. [Upload](../internal/modules/tradingrecord/contract/importartifact/upload.go)는 검증된 업로드 권위 응답의
   Member revision을 명시 인자로 받는다. 짧은 preflight Tx에서 Member 공유 잠금과 revision 일치를
   확인하고 Account→Book→Session의 owner·Guard·세대를 확인한다. 이 단계에서 거절하면 파일을 읽거나
   Artifact ID를 할당하지 않는다.
2. ID·후보 준비와 암호화 파일 I/O를 수행한다. Worker는 기존 journal 만료·참조 규칙으로 후보를 복구할 수 있다.
3. 등록 Tx에서 Member→후보 행→Account→Book→Session→원 키 순서로 접근한다. Member 차단은
   `ErrAuthorityDenied`이며, 행 부재·revision 불일치·SQL 의존성 장애는 `ErrAuthorityUnavailable`이다.
   요청 취소와 기한 만료는 별도로 전달한다. 신규 저장과 replay는 모두 최종 Member와 Guard를 확인하며,
   등록 결과가 미확정이면 기존 후보 보존과 같은 키 복구 규칙을 적용한다.

[Go SQL 경계](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/authority.go)는
Auth 소유의 `lock_trading_import_upload_member(bigint,bigint)` 호출 규약을 사용한다. 격리 PostgreSQL
fixture가 해당 함수와 실제 `FOR SHARE` 잠금을 설치한다. Core의 운영 후보 SQL·최소권한 EXECUTE,
issuer·Member Authority의 업로드 허용과 실제 구성 검증은 다음 적용 범위다.

## PostgreSQL 수용

- [신규 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/artifact_upload_authority_test.go)에서
  승인 부재·revision 불일치·비활성 Member·함수 부재가 파일 읽기 전에 실패하는지 확인했다.
- 암호화 준비 도중 별도 PostgreSQL 세션에서 Member를 철회하거나 revision을 바꾸는 경우를 검증했다.
  등록·replay를 거절하고 Artifact·Session version·원 키 매핑을 보존하며 미채택 후보를 정리했다.
- 등록 SQL이 실행될 때 별도 세션의 Member 변경 잠금이 거절되고, 커밋 뒤 Member 변경이 가능함을 확인했다.
  기존 후보 복구·Book 삭제·커밋 응답 유실과 원 키 복구도 격리 테스트로 함께 검증했다.

[격리 내부 HTTP](IMPORT_ARTIFACT_UPLOAD_HTTP_VERIFICATION.md)가 Session ID의 Book 확인, multipart 두 순서와
TLS 권위 fixture를 연결한다. 실제 Core 프로세스와의 권위 왕복·공개 중계, 전체 writer 잠금 순서 및 운영
전환은 후속 수용이다.
