# Import Artifact 업로드의 Go 내부 HTTP 검증

[Context ADR-095](https://github.com/refinvest-dev/context/blob/7763432eb8d87cd944ed52d6998b9b5948caae85/docs/TRADING_REVIEW_IMPORT_ARTIFACT_UPLOAD_POLICY.md)와
[Core 업로드 권위](https://github.com/refinvest-dev/core-api/pull/189)를 기준으로
[`NewImportArtifactUploadHTTP`](../internal/modules/tradingrecord/import_artifact.go)를 준비했다.
격리 route는 `POST /internal/trading-review/v1/import-sessions/{sessionId}/artifacts`다.

## 요청에서 등록까지

1. TLS, 전용 service caller grant와 RS256 업로드 scope, Core authority 응답과 원 위임의 일치를 확인한다.
   정상 권위를 얻은 owner와 경로 Session ID로 Go가 Book을 찾고 현재 Member·Guard·Session 세대를
   같은 preflight Tx에서 확인한다. 본문이 제공하는 owner·Book은 사용하지 않는다.
2. preflight Tx를 끝낸 뒤 multipart의 두 part와 최종 boundary를 읽는다. 최대 파일 50 MiB·metadata 8 KiB에
   더해 envelope는 50 MiB + 64 KiB, 최종 수용하는 part 헤더는 part당 8 KiB로 제한한다. Go multipart
   파서의 내부 헤더 예산도 적용된다. strict JSON으로 metadata의 필수 filename과 여섯 필드를 검증한다.
   두 part 순서 모두 파일을 제한된 메모리에 보관한다. 평문 임시 파일은 생성하지 않는다.
3. body 수신에 유한한 소켓 읽기 기한을 적용한다. 확인된 body timeout은 HTTP 서버가 request context를 함께
   취소해도 `504 REQUEST_DEADLINE_EXCEEDED`를 보존한다. 실제 연결 취소나 잘린 입력은 등록 전에 종료한다.
4. 기존 RIA1 저장 경로가 byte size·SHA-256·암호화를 검증하고, 캡처한 Session 세대와 Member revision을 가진
   [등록 Tx](IMPORT_ARTIFACT_UPLOAD_MEMBER_VERIFICATION.md)에서 후보를 채택한다. 신규 `201`과 기존 `200`은
   공통 Artifact DTO로 직렬화한다. 커밋 결과 미확정의 `503`은 요청 기한과도 구분한다.

standalone 처리의 `MaxInFlight`는 authority부터 파일 등록까지의 동시 요청을 제한한다. multipart 메모리
buffer와 기존 RIA1 작업 buffer는 겹칠 수 있다. 최대 파일·동시 트래픽에서 측정한 heap으로 운영 상한을
정하고, handler owner가 요청 접수를 닫고 join한 뒤 저장소와 권위 연결을 닫아야 한다.

## 증적과 후속 연결

- [multipart 경계](../internal/modules/tradingrecord/internal/adapter/inbound/http/importsession/upload_multipart_test.go)에서
  길이를 선언하지 않은 50 MiB와 50 MiB + 1 byte를 구분한다.
- [TLS·PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/artifact_upload_http_test.go)에서
  두 part 순서와 실제 등록·원 키 재호출, 업로드 scope·grant 분리와 소유권·Member 권위 거절 시 body 읽기 차단,
  수신 중 Session 세대 변경, 중복·malformed·checksum 오류, 읽기 기한과 연결 취소를 확인한다.
- 테스트는 서명된 fixture 토큰, 별도 TLS의 Core 권위 fixture 및 격리 PostgreSQL·로컬 저장소를 사용한다.
  Go Main의 명시적인 활성화·키 공급·drain, 실제 Core 프로세스의 JWT·CSRF와 multipart 원문 중계,
  처리량·메모리 부하 측정 및 서비스 전환은 후속 수용이다.
