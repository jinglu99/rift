import { requireNativeModule } from "expo";

type Mobilenet = {
  joined(): boolean;
  start(joinArg: string, name: string): void;
  status(): string;
  info(nodeId: string): Promise<string>;
};

export default requireNativeModule<Mobilenet>("Mobilenet");
