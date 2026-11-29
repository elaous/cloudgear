export class Service {
  token = process.env.SERVICE_TOKEN;
  constructor() {
    void process.env.SERVICE_CTOR;
  }
  run() {
    return process.env.SERVICE_RUN;
  }
  other() {
    return 1;
  }
}
